package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/radiusred/gh-codecrew/internal/config"
	"github.com/radiusred/gh-codecrew/internal/gh"
	"github.com/radiusred/gh-codecrew/internal/tracker"
)

// pieceFinish is a task delivered in parts, and PR #9 one of them: nothing
// closes the task yet, and the PR would close nothing.
func pieceFinish() *finishFake {
	f := cleanFinish()
	f.prs, f.closes = nil, nil
	f.stillOpen = -1
	f.mergeSHA = "d1ff00d"
	f.body = "## Adopts\n- #193 — a capture\n"
	f.text = tracker.PRText{Parts: []tracker.IssueRef{f.task.Ref}, Body: "Part of #7\n\nThe first half.", Commits: []string{"feat: half of it (#7)\n\nfix the parser for #7 as well"}}
	return f
}

func runPiece(f *finishFake, o finishOptions) (string, error) {
	o.piece = 9
	var buf bytes.Buffer
	err := runTaskFinish(finishCtx(f, crewRoles), &buf, f.task.Ref, o, false)
	return buf.String(), err
}

// The merge, one record on the task, the branch gone, and the task and the
// captures it adopted left as they were.
func TestPieceMergesAndLeavesTheTaskOpen(t *testing.T) {
	f := pieceFinish()
	out, err := runPiece(f, finishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := "merge,comment: " + tracker.PieceRecord(tracker.IssueRef{Repo: "o/r", Number: 9}, "d1ff00d", "myorg-coder[bot]") + ",delete task/7-x"
	if got := strings.Join(f.writes, ","); got != want {
		t.Errorf("wrote  %s\nwant   %s", got, want)
	}
	if len(f.merged) != 1 || f.merged[0] != "abc" {
		t.Errorf("merged %v, want the gated head", f.merged)
	}
	if len(f.closed) != 0 {
		t.Errorf("closed %v", f.closed)
	}
	for _, want := range []string{"merged PR #9\n", "recorded on o/r#7\n", "o/r#7 stays open\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestPieceDryRun(t *testing.T) {
	f := pieceFinish()
	var buf bytes.Buffer
	if err := runTaskFinish(finishCtx(f, crewRoles), &buf, f.task.Ref, finishOptions{piece: 9}, true); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"gate partial PR: ok\n", "would merge PR #9 (rebase)\n", "would comment on o/r#7: **Partial PR merged:** o/r#9", "would leave o/r#7 open\n", "would delete head task/7-x\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"closing PR", "adopted", "closes via"} {
		if strings.Contains(out, not) {
			t.Errorf("a partial finish mentions %q:\n%s", not, out)
		}
	}
	if len(f.writes) != 0 {
		t.Errorf("the dry run wrote %v", f.writes)
	}
}

func TestPieceGateRefusals(t *testing.T) {
	task := tracker.TitledIssue{Ref: tracker.IssueRef{Repo: "o/r", Number: 7}}
	for _, tc := range []struct {
		name, code string
		spoil      func(*finishFake)
	}{
		{"GitHub reads a closing reference", "PIECE_CLOSES_ISSUE", func(f *finishFake) { f.closes = []tracker.TitledIssue{task} }},
		{"the body closes it, GitHub's list lagging", "PIECE_CLOSES_ISSUE", func(f *finishFake) { f.text.Body += "\n\nCloses #7" }},
		{"a commit closes it", "PIECE_CLOSES_ISSUE", func(f *finishFake) { f.text.Commits = append(f.text.Commits, "feat: x\n\nFixes #7") }},
		{"GitHub reads one, the task's name in its own case", "PIECE_CLOSES_ISSUE", func(f *finishFake) {
			f.closes = []tracker.TitledIssue{{Ref: tracker.IssueRef{Repo: "O/R", Number: 7}}}
		}},
		{"GitHub links another issue", "PIECE_CLOSES_ISSUE", func(f *finishFake) {
			f.closes = []tracker.TitledIssue{{Ref: tracker.IssueRef{Repo: "o/r", Number: 99}}}
		}},
		{"a commit closes another issue", "PIECE_CLOSES_ISSUE", func(f *finishFake) { f.text.Commits = append(f.text.Commits, "fix: x\n\nCloses #99") }},
		{"a commit closes one in another repo", "PIECE_CLOSES_ISSUE", func(f *finishFake) { f.text.Commits = append(f.text.Commits, "fixes x/y#99") }},
		{"commits GitHub does not list", "PIECE_TOO_LONG", func(f *finishFake) { f.text.Truncated = true }},
		{"no link", "PIECE_UNLINKED", func(f *finishFake) { f.text.Parts = nil }},
		{"another task's part", "PIECE_UNLINKED", func(f *finishFake) { f.text.Parts[0].Number = 70 }},
		{"merged already", "NO_PR", func(f *finishFake) { f.pr.Open, f.pr.Merged = false, true }},
		{"closed", "NO_PR", func(f *finishFake) { f.pr.Open = false }},
		// And the gates the closing pull request gets, on this one.
		{"gated task", "GATED", func(f *finishFake) { f.task.Labels = append(f.task.Labels, tracker.LabelNeedsDecision) }},
		{"another seat", "NOT_OWNER", func(f *finishFake) { f.viewer = "myorg-reviewy[bot]" }},
		{"another base", "WRONG_BASE", func(f *finishFake) { f.pr.BaseRef = "task/7-first" }},
		{"no checks", "NO_CHECKS", func(f *finishFake) { setChecks(f, "none") }},
		{"running checks", "CHECKS_PENDING", func(f *finishFake) { setChecks(f, "running") }},
		{"failed checks", "CHECKS_FAILING", func(f *finishFake) { setChecks(f, "failed") }},
		{"no review", "NO_HOLDER_REVIEW", func(f *finishFake) { f.pr.ApprovedBy = nil }},
		{"an old approval", "APPROVAL_STALE", func(f *finishFake) {
			f.pr.ApprovedBy, f.pr.StaleApprovals = nil, []tracker.Approval{{Login: "myorg-reviewy[bot]", Commit: "0ld"}}
		}},
		{"an uncounted review", "REVIEW_NOT_COUNTED", func(f *finishFake) { f.pr.ReviewDecision = "REVIEW_REQUIRED" }},
	} {
		f := pieceFinish()
		tc.spoil(f)
		_, err := runPiece(f, finishOptions{})
		t.Log(tc.name)
		wantRefused(t, f, err, tc.code)
	}
}

// What cannot be read cannot be ruled out: the merge does not happen.
func TestPieceStopsOnAnUnreadablePullRequest(t *testing.T) {
	for _, spoil := range []func(*finishFake){
		func(f *finishFake) { f.textErr = errors.New("HTTP 502") },
		func(f *finishFake) { f.closesErr = errors.New("HTTP 502") },
	} {
		f := pieceFinish()
		spoil(f)
		if _, err := runPiece(f, finishOptions{}); err == nil || len(f.merged) != 0 {
			t.Errorf("err %v, merged %v", err, f.merged)
		}
	}
}

// After the merge nothing refuses: a record that will not post is printed
// for a human to post, and a task that closed anyway is said to have.
func TestPieceAfterTheMergeOnlyNotes(t *testing.T) {
	f := pieceFinish()
	f.commented = errors.New("HTTP 403")
	f.stillOpen = 0
	out, err := runPiece(f, finishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"note: could not record the merge on o/r#7 (HTTP 403); post it by hand: **Partial PR merged:** o/r#9 as d1ff00d", "note: o/r#7 is closed after the merge"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
}

// --wait watches the partial pull request, and its own gate is read again
// with the others: a body edited to close the task during the wait refuses.
func TestPieceWaits(t *testing.T) {
	fakeClock(t)
	for code, during := range map[string]func(*finishFake){
		"":                   func(*finishFake) {},
		"PIECE_CLOSES_ISSUE": func(f *finishFake) { f.text.Body += "\nCloses #7" },
	} {
		f := pieceFinish()
		setChecks(f, "running")
		f.onRead = func(n int) error {
			if n == 2 {
				setChecks(f, "green")
				during(f)
			}
			return nil
		}
		_, err := runPiece(f, finishOptions{wait: true, timeout: defaultWaitTimeout})
		if code != "" {
			wantRefused(t, f, err, code)
		} else if err != nil || len(f.merged) != 1 {
			t.Errorf("err %v, merged %v", err, f.merged)
		}
	}
}

// Plain task finish is not a way round: it still takes only the pull
// request that closes the task.
func TestPlainFinishIgnoresAPartialPullRequest(t *testing.T) {
	f := pieceFinish()
	err := runTaskFinish(finishCtx(f, crewRoles), io.Discard, f.task.Ref, finishOptions{}, false)
	wantRefused(t, f, err, "NO_PR")
}

// A closing keyword added to a partial pull request at the end of a wait is
// seen by the last look: the merge would close the task.
func TestPieceIsReadAgainAtTheLastLook(t *testing.T) {
	for code, change := range map[string]func(*tracker.PRText){
		"PIECE_CLOSES_ISSUE": func(text *tracker.PRText) { text.Body += "\nCloses #7" },
		"PIECE_UNLINKED":     func(text *tracker.PRText) { text.Parts = nil },
	} {
		fakeClock(t)
		f := pieceFinish()
		setChecks(f, "running")
		f.onRead = func(n int) error {
			if n > 1 {
				setChecks(f, "green")
			}
			if n == 5 {
				change(&f.text)
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{piece: 9})
		wantRefused(t, f, err, code)
	}
}

// piecesFake is a closeFake with pull requests to ask about.
type piecesFake struct {
	*closeFake
	text map[int]tracker.PRText
	err  error
}

func (f piecesFake) PRText(_ string, n int) (tracker.PRText, error) {
	if f.err != nil {
		return tracker.PRText{}, f.err
	}
	text, ok := f.text[n]
	if !ok {
		return text, errors.New("gh api: HTTP 404: Not Found")
	}
	return text, nil
}

// The record of a milestone reads a task's partial pull requests too: a
// decision made on one is on no pull request that closes the task. A comment
// that names anything else is noted, and stops nothing.
func TestCloseGathersThePartialPullRequestsRecords(t *testing.T) {
	task := tracker.IssueRef{Repo: "o/r", Number: 7}
	recorded := func(n int) tracker.Comment {
		return tracker.Comment{Author: "myorg-coder[bot]", Body: tracker.PieceRecord(tracker.IssueRef{Repo: "o/r", Number: n}, "abc", "myorg-coder[bot]")}
	}
	decision := []tracker.Comment{{Author: "myorg-coder[bot]", Body: "**Decision:** split here", URL: "u"}}
	f := piecesFake{&closeFake{comments: map[int][]tracker.Comment{
		7: {recorded(9), recorded(10), recorded(11), recorded(12)},
		9: decision, 10: decision, 11: decision, 12: decision,
	}}, map[int]tracker.PRText{
		9:  {Merged: true, Parts: []tracker.IssueRef{{Repo: "o/r", Number: 7}}},
		10: {Merged: false, Parts: []tracker.IssueRef{{Repo: "o/r", Number: 7}}},
		11: {Merged: true, Parts: []tracker.IssueRef{{Repo: "o/r", Number: 70}}},
	}, nil}
	m := &tracker.Milestone{Ref: tracker.IssueRef{Repo: "o/r", Number: 1}, Tasks: []tracker.IssueRef{task}}
	records, summaries, notes, err := gatherRecords(&ctx{t: f}, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Source != "o/r#9" {
		t.Errorf("records = %+v, want the partial pull request's decision alone", records)
	}
	if len(summaries) != 1 || summaries[0] != "o/r#7: o/r#9" || len(notes) != 3 {
		t.Fatalf("summaries = %q, notes = %q", summaries, notes)
	}
	for i, want := range []string{"#10 as a merged partial pull request, and it has not merged", "#11 as a merged partial pull request, and it has no line", "#12 as a merged partial pull request, and it is no pull request"} {
		if !strings.HasPrefix(notes[i], "note: ") || !strings.Contains(notes[i], want) {
			t.Errorf("note %d = %q, want %q", i, notes[i], want)
		}
	}

	// A read that failed is not a bad comment: the records may be real.
	f.err = errors.New("HTTP 502")
	if _, _, _, err := gatherRecords(&ctx{t: f}, m); err == nil {
		t.Error("a failed read passed for a bad record")
	}
}

// A script that passes an unset number asked for a part, not for the task.
func TestPieceMustNotBeEmpty(t *testing.T) {
	for _, args := range [][]string{{"7", "--piece", ""}, {"7", "--piece="}, {"--piece", " ", "7"}} {
		if err := taskFinish(io.Discard, args); err == nil || !strings.Contains(err.Error(), "--piece is empty") {
			t.Errorf("%q: err = %v", args, err)
		}
	}
}

// An argument too many ends the flags, so a --piece after it is unread. With
// a pull request that closes the task there to merge, nothing may be.
func TestFinishRefusesLeftoverArguments(t *testing.T) {
	for _, args := range [][]string{
		{"7", "34", "--piece", "9"},
		{"7", "--dry-run", "34", "--piece", "9"},
		{"--operator-confirm", "7", "--piece", "9"},
		{"7", "--", "--piece", "9"},
	} {
		f := cleanFinish()
		var out bytes.Buffer
		err := finishArgs(&out, args, func() (*ctx, error) { return finishCtx(f, crewRoles), nil })
		if err == nil || !strings.Contains(err.Error(), "one argument too many") || out.Len() != 0 || len(f.writes) != 0 {
			t.Errorf("%q: err = %v, wrote %v, printed %q", args, err, f.writes, out.String())
		}
	}
	// The same project, with the task on either side of the flags.
	for _, args := range [][]string{{"7", "--dry-run"}, {"--dry-run", "7"}} {
		var out bytes.Buffer
		err := finishArgs(&out, args, func() (*ctx, error) { return finishCtx(cleanFinish(), crewRoles), nil })
		if err != nil || !strings.Contains(out.String(), "would merge PR #9") {
			t.Errorf("%q: err = %v, printed %q", args, err, out.String())
		}
	}
}

// A record left out is said on every path of the close: live and dry, with
// the milestone document missing and with it merged.
func TestCloseSaysWhichPartialRecordsItLeftOut(t *testing.T) {
	for _, hasDoc := range []bool{false, true} {
		for _, dryRun := range []bool{false, true} {
			f := piecesFake{closeFake: &closeFake{
				milestone: tracker.Milestone{Ref: tracker.IssueRef{Repo: "o/r", Number: 5}, Title: "M2: Two", Tasks: []tracker.IssueRef{{Repo: "o/r", Number: 6}}},
				tasks:     map[int]tracker.Task{6: {Closed: true}},
				body:      "## Goal\nx\n\n## Requirements\n- **M2-R1** — a thing\n",
				comments: map[int][]tracker.Comment{
					5: {{Author: "davison", Body: "**M2-R1 — satisfied.** ran it"}},
					6: {{Body: tracker.PieceRecord(tracker.IssueRef{Repo: "o/r", Number: 12}, "", "x")}},
				},
				hasDoc: hasDoc,
			}}
			cfg := &config.Config{Codecrew: "1.0", Hub: "self", Roles: crewRoles}
			var out bytes.Buffer
			p, _, err := planClose(&ctx{cfg: cfg, roles: cfg, current: "o/r", hub: "o/r", t: f}, 2, dryRun, &out)
			if err != nil {
				t.Fatal(err)
			}
			if dryRun {
				p.print(&out)
			}
			if n := strings.Count(out.String(), "records #12 as a merged partial pull request, and it is no pull request"); n != 1 {
				t.Errorf("document %v, dry run %v: said %d times:\n%s", hasDoc, dryRun, n, out.String())
			}
		}
	}
}

// Without --wait too: what the gates passed is read again before the merge.
func TestPieceIsReadAgainBeforeTheMerge(t *testing.T) {
	f := pieceFinish()
	f.onRead = func(n int) error {
		if n == 2 {
			f.text.Commits = append(f.text.Commits, "fix: b\n\nFixes #7")
		}
		return nil
	}
	_, err := runPiece(f, finishOptions{})
	wantRefused(t, f, err, "PIECE_CLOSES_ISSUE")
}

// A push during the gates' read that also adds a closing keyword is a push
// first, for a partial pull request as for any.
func TestPieceNamesAPushFirst(t *testing.T) {
	fakeClock(t)
	f := pieceFinish()
	setChecks(f, "running")
	f.onRead = func(n int) error {
		if n > 1 {
			setChecks(f, "green")
		}
		if n == 4 {
			f.pr.HeadSHA, f.text.Body = "def", "Closes #7"
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{piece: 9})
	wantRefused(t, f, err, "HEAD_MOVED")
}

// Every refusal of the last look holds for a partial pull request: it takes
// the same path to the merge.
func TestPieceHeedsTheLastLook(t *testing.T) {
	for code, change := range map[string]func(*finishFake){
		"CHECKS_FAILING":   func(f *finishFake) { setChecks(f, "failed") },
		"WRONG_BASE":       func(f *finishFake) { f.pr.BaseRef = "other" },
		"NO_HOLDER_REVIEW": func(f *finishFake) { f.pr.ApprovedBy = nil },
		"PR_COMMENTED": func(f *finishFake) {
			f.prComments = []tracker.Comment{{Author: "davison", URL: "u"}}
		},
	} {
		fakeClock(t)
		f := pieceFinish()
		setChecks(f, "running")
		f.onRead = func(n int) error {
			if n > 1 {
				setChecks(f, "green")
			}
			if n == 5 {
				change(f)
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{piece: 9})
		wantRefused(t, f, err, code)
	}
}

// The gate on what GitHub renders, through the reader the verb uses: every
// body in the tracker's fixture, and each one that does not link the task by
// a line of plain text is refused.
func TestPieceGateReadsWhatGitHubRenders(t *testing.T) {
	var cases []struct {
		Name, Markdown, HTML string
		PartOf               bool
	}
	data, err := os.ReadFile("../tracker/testdata/rendered.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, err %v", len(cases), err)
	}
	orig := gh.Command
	t.Cleanup(func() { gh.Command = orig })
	task := tracker.IssueRef{Repo: "radiusred/gh-codecrew", Number: 475}
	for _, tc := range cases {
		body, err := json.Marshal(map[string]any{"body": tc.Markdown, "body_html": tc.HTML, "commits": 0})
		if err != nil {
			t.Fatal(err)
		}
		gh.Command = func(_ string, args ...string) *exec.Cmd {
			switch last := args[len(args)-1]; {
			case args[1] == "graphql":
				return exec.Command("printf", "%s", "{}")
			case strings.Contains(last, "/commits"):
				return exec.Command("printf", "%s", "[]")
			}
			return exec.Command("printf", "%s", string(body))
		}
		want := "PIECE_UNLINKED"
		switch {
		case tc.PartOf:
			want = ""
		case tc.Name == "closes":
			want = "PIECE_CLOSES_ISSUE"
		}
		refused, err := pieceRefusal(tracker.GitHub{}, task, tracker.PR{Repo: task.Repo, Number: 9, Open: true})
		if err != nil {
			t.Fatal(err)
		}
		var r refusal
		errors.As(refused, &r)
		if r.Code != want {
			t.Errorf("%s: %q: %v, want %q", tc.Name, tc.Markdown, refused, want)
		}
	}
}

// readsGitHub is the fake with what is written on the pull request read as
// the verb reads it from GitHub, so that a test covers the reader and what
// the verb makes of it together.
type readsGitHub struct{ *finishFake }

func (r readsGitHub) Discussion(pr tracker.IssueRef) ([]tracker.Comment, error) {
	return tracker.GitHub{}.Discussion(pr)
}
func (r readsGitHub) PRText(repo string, n int) (tracker.PRText, error) {
	return tracker.GitHub{}.PRText(repo, n)
}

// answerGH answers each gh call with what reply returns for its arguments,
// joined by spaces.
func answerGH(t *testing.T, reply func(line string) string) {
	t.Helper()
	orig := gh.Command
	t.Cleanup(func() { gh.Command = orig })
	gh.Command = func(_ string, args ...string) *exec.Cmd {
		return exec.Command("printf", "%s", reply(strings.Join(args, " ")))
	}
}

// A person's old approval, on the second page of the reviews, that was edited
// after the call: the first read already has the new text, and only the time
// of the edit tells it from what the caller has read.
func TestWaitSeesAnEditedApprovalOnTheSecondPage(t *testing.T) {
	const url = "https://github.com/o/r/pull/9#pullrequestreview-2"
	for name, tc := range map[string]struct {
		edited time.Duration // from the call
		code   string
	}{
		"edited after the call":  {time.Second, "PR_COMMENTED"},
		"edited before the call": {-time.Minute, ""},
	} {
		fakeClock(t)
		page := func(url, body, edited string, more bool) string {
			return fmt.Sprintf(`{"data":{"repository":{"pullRequest":{"reviews":{"nodes":[{"state":"APPROVED","body":%q,"url":%q,"submittedAt":"2025-12-01T00:00:00Z","lastEditedAt":%s,"author":{"__typename":"User","login":"davison"}}],"pageInfo":{"hasNextPage":%v,"endCursor":"two"}}}}}}`, body, url, edited, more)
		}
		second := page(url, "Please reopen this PR for a full review.", `"`+now().Add(tc.edited).Format(time.RFC3339)+`"`, false)
		answerGH(t, func(line string) string {
			switch {
			case strings.HasSuffix(line, "after=two"):
				return second
			case strings.HasPrefix(line, "api graphql"):
				return page("https://github.com/o/r/pull/9#pullrequestreview-1", "Good.", "null", true)
			}
			return "[]"
		})
		f := runningFinish()
		f.onRead = func(n int) error {
			if n > 1 {
				setChecks(f, "green")
			}
			return nil
		}
		c := finishCtx(f, crewRoles)
		c.t = readsGitHub{f}
		err := runTaskFinish(c, io.Discard, f.task.Ref, finishOptions{wait: true, timeout: defaultWaitTimeout}, false)
		t.Log(name)
		if tc.code == "" {
			if err != nil || len(f.merged) != 1 {
				t.Errorf("err %v, merged %v", err, f.merged)
			}
			continue
		}
		wantRefused(t, f, err, tc.code)
		if err == nil || !strings.Contains(err.Error(), url) {
			t.Errorf("the refusal does not link the review: %v", err)
		}
		if f.prReads != 1 {
			t.Errorf("%d reads of the pull request, want the gates' one: the refusal came after a poll", f.prReads)
		}
	}
}

// The link of a partial pull request can be changed to lead to another issue
// with its label, the head, the base and the checks as they were. The gate is
// asked again before the merge, without --wait too, and on what is there then.
func TestPieceFollowsTheLinkAgainBeforeTheMerge(t *testing.T) {
	for name, tc := range map[string]struct {
		last int // the issue the link leads to at the last read
		code string
	}{
		"to another issue": {13, "PIECE_UNLINKED"},
		"unchanged":        {7, ""},
	} {
		bodies := 0
		answerGH(t, func(line string) string {
			if strings.Contains(line, "/commits") {
				return `[{"commit":{"message":"feat: a part (#7)"}}]`
			}
			bodies++
			to := 7
			if bodies > 1 {
				to = tc.last
			}
			address := fmt.Sprintf("https://github.com/o/r/issues/%d", to)
			return fmt.Sprintf(`{"commits":1,"body":"Part of [#7](%s)","body_html":"<p>Part of <a href=\"%s\">#7</a></p>"}`, address, address)
		})
		f := pieceFinish()
		c := finishCtx(f, crewRoles)
		c.t = readsGitHub{f}
		err := runTaskFinish(c, io.Discard, f.task.Ref, finishOptions{piece: 9}, false)
		t.Log(name)
		if bodies != 2 {
			t.Errorf("%d reads of the body, want the gate's and the last", bodies)
		}
		if tc.code != "" {
			wantRefused(t, f, err, tc.code)
		} else if err != nil || len(f.merged) != 1 {
			t.Errorf("err %v, merged %v", err, f.merged)
		}
	}
}
