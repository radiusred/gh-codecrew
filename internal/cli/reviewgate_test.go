package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/radiusred/gh-codecrew/internal/config"
	"github.com/radiusred/gh-codecrew/internal/tracker"
)

// finishRefusal plans a finish that must be refused and returns the
// refusal; nothing may be written, and no run handed back.
func finishRefusal(t *testing.T, f *finishFake, roles map[string]config.Role, operatorConfirm, bypass bool) refusal {
	t.Helper()
	p, run, err := planFinish(finishCtx(f, roles), f.task.Ref, operatorConfirm, bypass)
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
	p, _, _ := planFinish(finishCtx(staleHead(), crewRoles), tracker.IssueRef{Repo: "o/r", Number: 7}, false, false)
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
	p, run, err := planFinish(finishCtx(f, nil), f.task.Ref, true, false)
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
	if r.Code != "WRONG_BASE" || !strings.Contains(r.Detail, `"release/1"`) || !strings.Contains(r.Detail, "gh pr edit 9 --base main") {
		t.Errorf("refusal = %v", r)
	}
	p, _, _ := planFinish(finishCtx(f, crewRoles), f.task.Ref, false, false)
	if l := gateLine(p, "base branch"); !strings.Contains(l, "refused[WRONG_BASE]") {
		t.Errorf("base branch: %q", l)
	}
	f.viewer = "davison"
	if r := finishRefusal(t, f, crewRoles, true, true); r.Code != "WRONG_BASE" {
		t.Errorf("--bypass: %v", r)
	}
}
