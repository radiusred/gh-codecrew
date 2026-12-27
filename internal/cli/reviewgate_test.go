package cli

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/radiusred/gh-codecrew/internal/config"
	"github.com/radiusred/gh-codecrew/internal/tracker"
)

// finishRefusal plans a finish that must be refused and returns the
// refusal; nothing may be written, and no run handed back.
func finishRefusal(t *testing.T, f *finishFake, roles map[string]config.Role, operatorConfirm, bypass bool) refusal {
	t.Helper()
	p, run, err := planFinish(finishCtx(f, roles), f.task.Ref, finishOptions{operatorConfirm: operatorConfirm, bypass: bypass})
	if err != nil {
		t.Fatal(err)
	}
	var r refusal
	if !errors.As(p.refusal, &r) {
		t.Fatalf("not refused: %v", p.refusal)
	}
	if run != nil || len(f.writes) != 0 {
		t.Errorf("a refused finish has a run (%v) or wrote %v", run != nil, f.writes)
	}
	return r
}

// staleHead is cleanFinish after a push the reviewer never saw: its
// approval is on the commit before.
func staleHead() *finishFake {
	f := cleanFinish()
	f.pr.ApprovedBy = nil
	f.pr.StaleApprovals = []tracker.Approval{{Login: "myorg-reviewy[bot]", Commit: "0ld"}}
	return f
}

// An approval of an earlier commit says nothing about the head that would
// merge (M25-R5). Only a repository rule makes GitHub withdraw it, so the
// verb refuses for itself — GitHub's own decision still reading APPROVED.
func TestFinishRefusesAnApprovalOfAnEarlierHead(t *testing.T) {
	r := finishRefusal(t, staleHead(), crewRoles, false, false)
	if r.Code != "APPROVAL_STALE" {
		t.Fatalf("refusal = %v", r)
	}
	for _, want := range []string{"@myorg-reviewy[bot]", "0ld", "abc"} {
		if !strings.Contains(r.Detail, want) {
			t.Errorf("detail lacks %q: %s", want, r.Detail)
		}
	}

	// The dry run shows it as a gate of its own, after the review it is about.
	p, _, _ := planFinish(finishCtx(staleHead(), crewRoles), tracker.IssueRef{Repo: "o/r", Number: 7}, finishOptions{})
	if l := gateLine(p, "review"); !strings.HasSuffix(l, ": ok") {
		t.Errorf("review: %q", l)
	}
	if l := gateLine(p, "approval on the current head"); !strings.Contains(l, "refused[APPROVAL_STALE]") {
		t.Errorf("approval: %q", l)
	}

	// Neither override reaches past a routed reviewer.
	f := staleHead()
	f.viewer = "davison"
	if r := finishRefusal(t, f, crewRoles, true, true); r.Code != "APPROVAL_STALE" {
		t.Errorf("--operator-confirm --bypass: %v", r)
	}

	// Someone else's stale approval is not the holder's: no review yet.
	f = staleHead()
	f.pr.StaleApprovals[0].Login = "passerby"
	if r := finishRefusal(t, f, crewRoles, false, false); r.Code != "NO_HOLDER_REVIEW" {
		t.Errorf("a passer-by's stale approval: %v", r)
	}
}

// With the reviewer seat operator-held, any non-author's approval counts and
// is held to the same head — but the operator may still answer for the head
// themselves, which is what --operator-confirm records.
func TestFinishStaleApprovalInTheSoloTier(t *testing.T) {
	f := staleHead()
	if r := finishRefusal(t, f, nil, false, false); r.Code != "APPROVAL_STALE" {
		t.Errorf("refusal = %v", r)
	}
	f.pr.StaleApprovals[0].Login = f.pr.Author
	if r := finishRefusal(t, f, nil, false, false); r.Code != "NO_NONDOER_APPROVAL" {
		t.Errorf("the author's own: %v", r)
	}

	f = staleHead()
	f.viewer = "davison"
	f.comments = []tracker.Comment{{Author: "davison", Body: tracker.StartRecord("davison")}}
	p, run, err := planFinish(finishCtx(f, nil), f.task.Ref, finishOptions{operatorConfirm: true})
	if err != nil || p.refusal != nil || run == nil {
		t.Fatalf("--operator-confirm over a stale approval: err %v refusal %v", err, p.refusal)
	}
	if l := gateLine(p, "approval on the current head"); !strings.HasSuffix(l, ": not applicable") {
		t.Errorf("approval: %q", l)
	}
	if l := gateLine(p, "operator confirmation"); !strings.HasSuffix(l, ": ok") {
		t.Errorf("the confirmation is not recorded: %q", l)
	}
}

// A PR into another branch would merge, close nothing it says it closes and
// leave the default branch without the work.
func TestFinishRefusesAnotherBase(t *testing.T) {
	f := cleanFinish()
	f.pr.BaseRef = "release/1"
	r := finishRefusal(t, f, crewRoles, false, false)
	if r.Code != "WRONG_BASE" || !strings.Contains(r.Detail, `"release/1"`) || !strings.Contains(r.Detail, "gh pr edit 9 --repo o/r --base 'main'") {
		t.Errorf("refusal = %v", r)
	}
	p, _, _ := planFinish(finishCtx(f, crewRoles), f.task.Ref, finishOptions{})
	if l := gateLine(p, "base branch"); !strings.Contains(l, "refused[WRONG_BASE]") {
		t.Errorf("base branch: %q", l)
	}
	f.viewer = "davison"
	if r := finishRefusal(t, f, crewRoles, true, true); r.Code != "WRONG_BASE" {
		t.Errorf("--bypass: %v", r)
	}
}

// A real PR into another branch: GitHub reads no closing keyword on it, so
// the task has no closing PR to find. It is named for what it is instead of
// reported absent — from its body, which merges nothing.
func TestFinishNamesAClosingPRGitHubIgnoresForItsBase(t *testing.T) {
	f := cleanFinish()
	f.prs = nil
	f.open = []tracker.OpenPR{
		{Number: 3, BaseRef: "release/1", Body: "Closes #70"},
		{Number: 9, BaseRef: "release/1", Body: "Closes #7"},
	}
	r := finishRefusal(t, f, crewRoles, false, false)
	if r.Code != "WRONG_BASE" || !strings.Contains(r.Detail, "gh pr edit 9 --repo o/r --base 'main'") {
		t.Errorf("refusal = %v", r)
	}
	p, _, _ := planFinish(finishCtx(f, crewRoles), f.task.Ref, finishOptions{})
	if l := gateLine(p, "base branch"); !strings.Contains(l, "refused[WRONG_BASE]") {
		t.Errorf("base branch: %q", l)
	}
	if l := gateLine(p, "CI checks"); !strings.HasSuffix(l, ": not reached") {
		t.Errorf("CI checks: %q", l)
	}

	// The body alone never merges: into the default branch, what GitHub
	// does not list as closing the task is no closing PR.
	f.open[1].BaseRef = "main"
	if r := finishRefusal(t, f, crewRoles, false, false); r.Code != "NO_PR" {
		t.Errorf("a body GitHub does not read as closing: %v", r)
	}
	f.openErr = errors.New("HTTP 502")
	if r := finishRefusal(t, f, crewRoles, false, false); r.Code != "NO_PR" {
		t.Errorf("an unreadable listing: %v", r)
	}
}

// The merge request is pinned to a head and cannot be pinned to a base, so a
// PR retargeted after the gates read it, its head unchanged, is caught by a
// read just before the merge — on both merge paths, before anything is
// written, and again after the comments that come first.
func TestFinishRefusesARetargetAfterTheGates(t *testing.T) {
	for _, tc := range []struct {
		name       string
		bypass     bool
		retargetAt int // the PRInfo read that first shows the new base
		wrote      int
	}{
		{"the ordinary merge", false, 2, 0},
		{"the bypass merge", true, 2, 0},
		{"while the bypass comments post", true, 3, 2},
	} {
		f := cleanFinish()
		if tc.bypass {
			f.viewer, f.pr.ReviewDecision = "davison", "REVIEW_REQUIRED"
		}
		f.onRead = func(n int) error {
			if n == tc.retargetAt {
				f.pr.BaseRef = "release/1"
			}
			return nil
		}
		p, run, err := planFinish(finishCtx(f, crewRoles), f.task.Ref, finishOptions{bypass: tc.bypass})
		if err != nil || p.refusal != nil {
			t.Fatalf("%s: err %v refusal %v", tc.name, err, p.refusal)
		}
		var r refusal
		if err := run(&bytes.Buffer{}); !errors.As(err, &r) || r.Code != "WRONG_BASE" {
			t.Errorf("%s: err = %v, want WRONG_BASE", tc.name, err)
		}
		if len(f.merged) != 0 || len(f.writes) != tc.wrote {
			t.Errorf("%s: merges %v, writes %v", tc.name, f.merged, f.writes)
		}
	}
}

// A finish that does not wait reads again before the merge everything the
// merge request is not pinned to, on both merge paths, and once more after
// its own comments.
func TestFinishReadsTheGatesAgainBeforeTheMerge(t *testing.T) {
	for name, tc := range map[string]struct {
		code   string
		change func(*finishFake)
	}{
		"approval gone stale, same head": {"APPROVAL_STALE", func(f *finishFake) {
			f.pr.ApprovedBy, f.pr.StaleApprovals = nil, []tracker.Approval{{Login: "myorg-reviewy[bot]", Commit: "bbbbbbb"}}
		}},
		"approval withdrawn":       {"NO_HOLDER_REVIEW", func(f *finishFake) { f.pr.ApprovedBy = nil }},
		"GitHub stops counting it": {"REVIEW_NOT_COUNTED", func(f *finishFake) { f.pr.ReviewDecision = "REVIEW_REQUIRED" }},
		"the head moved":           {"HEAD_MOVED", func(f *finishFake) { f.pr.HeadSHA = "def" }},
		"the PR was closed":        {"NO_PR", func(f *finishFake) { f.pr.Open = false }},
		"a check failed":           {"CHECKS_FAILING", func(f *finishFake) { setChecks(f, "failed") }},
		"a check runs again":       {"CHECKS_PENDING", func(f *finishFake) { setChecks(f, "running") }},
		"a gate was raised":        {"GATED", func(f *finishFake) { f.task.Labels = append(f.task.Labels, tracker.LabelNeedsDecision) }},
		"the task was closed":      {"CLOSED", func(f *finishFake) { f.task.Closed = true }},
	} {
		for _, at := range []struct {
			bypass      bool
			read, wrote int
		}{{false, 2, 0}, {true, 2, 0}, {true, 3, 2}} {
			if at.bypass && tc.code == "REVIEW_NOT_COUNTED" {
				continue // what the bypass is for
			}
			f := cleanFinish()
			if at.bypass {
				f.viewer, f.pr.ReviewDecision = "davison", "REVIEW_REQUIRED"
			}
			p, run, err := planFinish(finishCtx(f, crewRoles), f.task.Ref, finishOptions{bypass: at.bypass})
			if err != nil || p.refusal != nil {
				t.Fatalf("%s: err %v refusal %v", name, err, p.refusal)
			}
			if at.read == 2 {
				tc.change(f)
			} else {
				posted := 0
				f.onComment = func() {
					if posted++; posted == at.wrote {
						tc.change(f)
					}
				}
			}
			var r refusal
			if err := run(&bytes.Buffer{}); !errors.As(err, &r) || r.Code != tc.code {
				t.Errorf("%s, %+v: err = %v, want %s", name, at, err, tc.code)
			}
			if len(f.merged) != 0 || len(f.writes) != at.wrote {
				t.Errorf("%s, %+v: merges %v, writes %v", name, at, f.merged, f.writes)
			}
		}
	}
}

// The dry run and the live one say the same of a fork's head: it stays.
func TestFinishLeavesAForksHead(t *testing.T) {
	for _, piece := range []int{0, 9} {
		f := cleanFinish()
		if piece != 0 {
			f = pieceFinish()
		}
		f.pr.CrossRepo = true
		var dry, live bytes.Buffer
		if err := runTaskFinish(finishCtx(f, crewRoles), &dry, f.task.Ref, finishOptions{piece: piece}, true); err != nil {
			t.Fatal(err)
		}
		if err := runTaskFinish(finishCtx(f, crewRoles), &live, f.task.Ref, finishOptions{piece: piece}, false); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(dry.String(), "would leave head "+f.pr.HeadRef+": it is in a fork\n") || strings.Contains(dry.String(), "delete head") {
			t.Errorf("dry run:\n%s", dry.String())
		}
		if !strings.Contains(live.String(), "left branch "+f.pr.HeadRef+": it is in a fork\n") || slices.ContainsFunc(f.writes, func(w string) bool { return strings.HasPrefix(w, "delete") }) {
			t.Errorf("live run wrote %v:\n%s", f.writes, live.String())
		}
	}
}

// An approval GitHub ties to no commit cannot be shown to be on the head.
func TestFinishNamesAnApprovalWithNoCommit(t *testing.T) {
	f := staleHead()
	f.pr.StaleApprovals[0].Commit = ""
	if r := finishRefusal(t, f, crewRoles, false, false); r.Code != "APPROVAL_STALE" || !strings.Contains(r.Detail, "names no commit, and its head is now abc") {
		t.Errorf("refusal = %v", r)
	}
}

// Run from the hub on a spoke's task, the command the refusal gives must
// reach the spoke's PR: the hub may have one with the same number.
func TestWrongBaseNamesTheSpokesPR(t *testing.T) {
	want := "gh pr edit 9 --repo o/spoke --base 'main'"
	spoke := func() *finishFake {
		f := cleanFinish()
		f.task.Ref.Repo, f.pr.Repo, f.pr.BaseRef = "o/spoke", "o/spoke", "release/1"
		return f // finishCtx runs the verb in o/r, the hub
	}
	if r := finishRefusal(t, spoke(), crewRoles, false, false); r.Code != "WRONG_BASE" || !strings.Contains(r.Detail, want) {
		t.Errorf("refusal = %v", r)
	}
	f := spoke()
	f.prs = nil
	f.open = []tracker.OpenPR{{Number: 9, BaseRef: "release/1", Body: "Closes #7"}}
	if r := finishRefusal(t, f, crewRoles, false, false); r.Code != "WRONG_BASE" || !strings.Contains(r.Detail, want) {
		t.Errorf("found by its body: %v", r)
	}
}

// The default branch and the PR's base can move together. The new base is
// then the default branch, and still not the one the gates read.
func TestFinishRefusesABaseThatMovedWithTheDefaultBranch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bypass  bool
		movedAt int
		wrote   int
	}{
		{"the ordinary merge", false, 2, 0},
		{"the bypass merge", true, 2, 0},
		{"while the bypass comments post", true, 3, 2},
	} {
		f := cleanFinish()
		if tc.bypass {
			f.viewer, f.pr.ReviewDecision = "davison", "REVIEW_REQUIRED"
		}
		f.onRead = func(n int) error {
			if n == tc.movedAt {
				f.pr.BaseRef, f.defaultBranch = "release/1", "release/1"
			}
			return nil
		}
		p, run, err := planFinish(finishCtx(f, crewRoles), f.task.Ref, finishOptions{bypass: tc.bypass})
		if err != nil || p.refusal != nil {
			t.Fatalf("%s: err %v refusal %v", tc.name, err, p.refusal)
		}
		var r refusal
		if err := run(&bytes.Buffer{}); !errors.As(err, &r) || r.Code != "WRONG_BASE" ||
			!strings.Contains(r.Detail, `now merges into "release/1", and the gates read it against "main"`) || !strings.Contains(r.Detail, "run the verb again") {
			t.Errorf("%s: err = %v, want WRONG_BASE naming both branches and a rerun", tc.name, err)
		}
		if len(f.merged) != 0 || len(f.writes) != tc.wrote {
			t.Errorf("%s: merges %v, writes %v", tc.name, f.merged, f.writes)
		}
	}
}

// Git allows shell syntax in a branch name, and the command is pasted.
func TestWrongBaseQuotesTheDefaultBranch(t *testing.T) {
	for branch, want := range map[string]string{
		"release(v2)": "--base 'release(v2)')",
		"it's;$HOME":  `--base 'it'\''s;$HOME')`,
	} {
		f := cleanFinish()
		f.defaultBranch = branch
		if r := finishRefusal(t, f, crewRoles, false, false); r.Code != "WRONG_BASE" || !strings.Contains(r.Detail, want) {
			t.Errorf("%s: refusal = %v", branch, r)
		}
	}
}
