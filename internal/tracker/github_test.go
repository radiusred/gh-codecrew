package tracker

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/radiusred/gh-codecrew/internal/gh"
)

// fakeGH stands a gh behind gh.Command for one test: `pr view` answers
// with a minimal open PR, `pr checks` fails with checksErr on stderr the
// way gh reports a GraphQL refusal, and the task-branch ref listing answers
// the way GitHub does. The fake is this test binary re-entered at
// TestHelperGH — no script, no PATH shim.
func fakeGH(t *testing.T, checksErr string, env ...string) {
	t.Helper()
	orig := gh.Command
	gh.Command = func(_ string, args ...string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestHelperGH$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), append([]string{"GH_HELPER=1", "GH_HELPER_CHECKS_STDERR=" + checksErr}, env...)...)
		return cmd
	}
	t.Cleanup(func() { gh.Command = orig })
}

// TestHelperGH is the fake gh's body; it is inert unless fakeGH re-enters
// the binary with GH_HELPER set.
func TestHelperGH(t *testing.T) {
	if os.Getenv("GH_HELPER") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	if len(args) >= 2 && args[0] == "pr" {
		switch args[1] {
		case "view":
			reviews := os.Getenv("GH_HELPER_REVIEWS_JSON")
			if reviews == "" {
				reviews = "[]"
			}
			fmt.Print(`{"state":"OPEN","reviewDecision":"","headRefName":"task/1-x","headRefOid":"abc","baseRefName":"main","mergeStateStatus":"BLOCKED","isCrossRepository":false,"mergedAt":"","author":{"login":"app/myorg-coder"},"reviews":`, reviews, `}`)
			os.Exit(0)
		case "checks":
			if body := os.Getenv("GH_HELPER_CHECKS_JSON"); body != "" {
				fmt.Print(body)
				os.Exit(0)
			}
			fmt.Fprint(os.Stderr, os.Getenv("GH_HELPER_CHECKS_STDERR"))
			os.Exit(1)
		}
	}
	// The ref listing, answered as GitHub answers it: each node's name has
	// the queried prefix removed. GH_HELPER_HAS_NEXT makes the page a
	// partial one.
	if len(args) >= 2 && args[0] == "api" && args[1] == "graphql" && slices.Contains(args, "prefix=refs/heads/task/") {
		hasNext := "false"
		if os.Getenv("GH_HELPER_HAS_NEXT") == "1" {
			hasNext = "true"
		}
		fmt.Printf(`{"data":{"repository":{"refs":{"nodes":[{"name":"8-cycle-1-record"},{"name":"14-cycle-2-record"},{"name":""}],"pageInfo":{"hasNextPage":%s}}}}}`, hasNext)
		os.Exit(0)
	}
	// The open-PR-by-head listing: the fake echoes the head filter it was
	// given, so the test can assert the `<owner>:<ref>` grammar reached gh.
	// The path is matched wherever it sits in the argument list, because
	// the call carries --paginate ahead of it.
	if len(args) >= 2 && args[0] == "api" && slices.ContainsFunc(args, func(a string) bool { return strings.HasSuffix(a, "/pulls") }) {
		if slices.Contains(args, "head=radiusred:task/8-cycle-1-record") {
			fmt.Print(`[{"number":41},{"number":42}]`)
			os.Exit(0)
		}
		fmt.Print(`[]`)
		os.Exit(0)
	}
	// An issue read or its comment listing, answered with the JSON the
	// test put in the environment — the path a body takes from GitHub
	// into the package. The REST path is found by prefix rather than by
	// position so a paginating reader's extra flags do not hide it.
	if len(args) >= 2 && args[0] == "api" {
		path := ""
		for _, a := range args[1:] {
			if strings.HasPrefix(a, "repos/") {
				path = a
				break
			}
		}
		if path != "" {
			if body := os.Getenv("GH_HELPER_COMMENTS_JSON"); body != "" && strings.Contains(path, "/comments") {
				fmt.Print(body)
				os.Exit(0)
			}
			if body := os.Getenv("GH_HELPER_ISSUE_JSON"); body != "" && !strings.Contains(path, "/comments") {
				fmt.Print(body)
				os.Exit(0)
			}
		}
	}
	fmt.Fprintf(os.Stderr, "fake gh: unexpected call %v", args)
	os.Exit(2)
}

// PRInfo carries the permission an installation token lacks as
// PR.ChecksUnreadable instead of the raw GraphQL error — the two verbatim
// shapes #198 recorded — and returns every other failure raw, the same
// message on an unrelated path included. The dry-run test injects the
// field through a fake tracker; this is the wiring that sets it.
func TestPRInfoMapsMissingChecksPermission(t *testing.T) {
	cases := []struct {
		stderr, want string
	}{
		{"GraphQL: Resource not accessible by integration (node.statusCheckRollup.nodes.0.commit.statusCheckRollup)", "checks: read"},
		{"GraphQL: Resource not accessible by integration (node.statusCheckRollup.nodes.0.commit.statusCheckRollup.contexts.nodes.0.checkSuite.workflowRun)", "actions: read"},
	}
	for _, tc := range cases {
		fakeGH(t, tc.stderr)
		pr, err := GitHub{}.PRInfo("o/r", 9)
		if err != nil {
			t.Fatalf("%q: PRInfo returned the raw error: %v", tc.want, err)
		}
		if pr.ChecksUnreadable != tc.want {
			t.Errorf("ChecksUnreadable = %q, want %q", pr.ChecksUnreadable, tc.want)
		}
		if pr.NoChecks || pr.ChecksOK || pr.ChecksPending {
			t.Errorf("%q: check state must stay unknown, got %+v", tc.want, pr)
		}
		if pr.Number != 9 || pr.Author != "myorg-coder" || !pr.Open {
			t.Errorf("%q: the PR's own state must survive the mapping: %+v", tc.want, pr)
		}
	}

	raw := "GraphQL: Resource not accessible by integration (repository.collaborators)"
	fakeGH(t, raw)
	pr, err := GitHub{}.PRInfo("o/r", 9)
	if err == nil || !strings.Contains(err.Error(), raw) {
		t.Fatalf("an unrelated refusal must surface raw, got err %v pr %+v", err, pr)
	}
	if pr.ChecksUnreadable != "" {
		t.Errorf("unrelated refusal classified as %q", pr.ChecksUnreadable)
	}

	fakeGH(t, "no checks reported on the 'task/1-x' branch")
	pr, err = GitHub{}.PRInfo("o/r", 9)
	if err != nil || !pr.NoChecks || pr.ChecksUnreadable != "" {
		t.Errorf("the checkless shape still maps to NoChecks: err %v pr %+v", err, pr)
	}
}

// `skipping` satisfies the CI gate beside `pass`: a job the committed
// workflow skipped is a check GitHub reported, which is what a docs-only
// pull request should produce (#191). Absence — the `[skip ci]` outcome —
// is the separate NoChecks case, and one pending or failing bucket still
// spoils the whole rollup.
func TestPRInfoSkippingChecksSatisfyTheGate(t *testing.T) {
	for _, tc := range []struct {
		name              string
		json              string
		ok, pending, none bool
	}{
		{"all skipped", `[{"bucket":"skipping"},{"bucket":"skipping"}]`, true, false, false},
		{"skipped beside pass", `[{"bucket":"pass"},{"bucket":"skipping"}]`, true, false, false},
		{"skipped beside pending", `[{"bucket":"skipping"},{"bucket":"pending"}]`, false, true, false},
		{"skipped beside fail", `[{"bucket":"skipping"},{"bucket":"fail"}]`, false, false, false},
		{"nothing reported", `[]`, false, false, true},
	} {
		fakeGH(t, "", "GH_HELPER_CHECKS_JSON="+tc.json)
		pr, err := GitHub{}.PRInfo("o/r", 9)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		// The two fields #392 reads: the policy's branch, and GitHub's own
		// view of whether the merge is blocked.
		if pr.BaseRef != "main" || pr.MergeStateStatus != "BLOCKED" {
			t.Errorf("%s: BaseRef=%q MergeStateStatus=%q, want main/BLOCKED", tc.name, pr.BaseRef, pr.MergeStateStatus)
		}
		if pr.ChecksOK != tc.ok || pr.ChecksPending != tc.pending || pr.NoChecks != tc.none {
			t.Errorf("%s: ChecksOK=%v ChecksPending=%v NoChecks=%v, want %v/%v/%v",
				tc.name, pr.ChecksOK, pr.ChecksPending, pr.NoChecks, tc.ok, tc.pending, tc.none)
		}
	}
}

// The stale sweep's listing is filtered at the server by ref prefix, and
// GitHub returns each ref's name with that prefix removed — so TaskBranches
// puts it back, and what the sweep reads is a branch name it can delete
// rather than a bare slug. The shape was read off radiusred/numberguess,
// the repo #167 was captured from. A nameless node is not a branch.
func TestTaskBranchesRestoresThePrefix(t *testing.T) {
	fakeGH(t, "")
	got, truncated, err := GitHub{}.TaskBranches("radiusred/numberguess")
	if err != nil {
		t.Fatalf("TaskBranches: %v", err)
	}
	want := []string{"task/8-cycle-1-record", "task/14-cycle-2-record"}
	if !slices.Equal(got, want) {
		t.Errorf("TaskBranches = %v, want %v", got, want)
	}
	if truncated {
		t.Error("a listing GitHub says has no next page must not read as truncated")
	}
	// A repo with more task branches than the page holds says so, and still
	// hands back the page it got.
	fakeGH(t, "", "GH_HELPER_HAS_NEXT=1")
	got, truncated, err = GitHub{}.TaskBranches("radiusred/numberguess")
	if err != nil || !truncated || !slices.Equal(got, want) {
		t.Errorf("truncated listing: %v %v %v", got, truncated, err)
	}
	_, _, err = GitHub{}.TaskBranches("numberguess")
	if err == nil {
		t.Error("a repo ref with no owner must refuse before the API call")
	}
}

// OpenPRsForBranch is the relation ClosingPRs cannot see — a PR open on a
// branch that references no issue — and the sweep will not delete a branch
// under one. The filter's grammar is `<owner>:<ref>`, and a branch name's
// slashes go through gh's own query building untouched.
func TestOpenPRsForBranch(t *testing.T) {
	fakeGH(t, "")
	got, err := GitHub{}.OpenPRsForBranch("radiusred/numberguess", "task/8-cycle-1-record")
	if err != nil || !slices.Equal(got, []int{41, 42}) {
		t.Errorf("OpenPRsForBranch = %v, %v", got, err)
	}
	got, err = GitHub{}.OpenPRsForBranch("radiusred/numberguess", "task/14-cycle-2-record")
	if err != nil || len(got) != 0 {
		t.Errorf("a branch with no open PR = %v, %v", got, err)
	}
	_, err = GitHub{}.OpenPRsForBranch("numberguess", "task/8-x")
	if err == nil {
		t.Error("a repo ref with no owner must refuse before the API call")
	}
}

// recordGH stands a gh behind gh.Command that records the arguments and
// answers with stdout, so a call's shape can be asserted without a
// GitHub. The command is `true`, which succeeds and prints nothing, with
// the answer piped in through the helper binary only where one is needed.
func recordGH(t *testing.T, stdout string) *[][]string {
	t.Helper()
	orig := gh.Command
	var calls [][]string
	gh.Command = func(_ string, args ...string) *exec.Cmd {
		calls = append(calls, args)
		return exec.Command("printf", "%s", stdout)
	}
	t.Cleanup(func() { gh.Command = orig })
	return &calls
}

// The two label calls are pass-throughs, so what is asserted is their
// shape: the listing is paginated, because a repository with more than a
// page of labels must not read as missing the protocol's, and the colour
// goes to the API as six hex digits with no leading "#", which the API
// rejects.
func TestLabelCalls(t *testing.T) {
	calls := recordGH(t, `[{"name":"bug","color":"d73a4a","description":"Something is broken"},{"name":"cc:task","color":"ededed","description":""}]`)
	got, err := GitHub{}.Labels("o/r")
	if err != nil {
		t.Fatal(err)
	}
	want := []Label{{"bug", "d73a4a", "Something is broken"}, {"cc:task", "ededed", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("Labels = %+v, want %+v", got, want)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %v", *calls)
	}
	line := strings.Join((*calls)[0], " ")
	for _, want := range []string{"--paginate", "repos/o/r/labels?per_page=100"} {
		if !strings.Contains(line, want) {
			t.Errorf("the listing call %q is missing %q", line, want)
		}
	}

	calls = recordGH(t, "")
	l, _ := ProtocolLabel(LabelNeedsDecision)
	if err := (GitHub{}).CreateLabel("o/r", l); err != nil {
		t.Fatal(err)
	}
	line = strings.Join((*calls)[0], " ")
	for _, want := range []string{"-X POST", "repos/o/r/labels", "name=" + l.Name, "color=" + l.Color, "description=" + l.Description} {
		if !strings.Contains(line, want) {
			t.Errorf("the create call %q is missing %q", line, want)
		}
	}
	if strings.Contains(line, "color=#") {
		t.Errorf("the colour reached the API with a leading #: %q", line)
	}

	// A restyle is the shape the call site builds: the name as the
	// repository spells it, carrying the protocol's colour and
	// description. It goes in the path segment and no new_name is sent,
	// so the label keeps its spelling — restyling is not renaming.
	calls = recordGH(t, "")
	repoSpelling := Label{Name: "CC:Needs-Decision", Color: l.Color, Description: l.Description}
	if err := (GitHub{}).UpdateLabel("o/r", repoSpelling); err != nil {
		t.Fatal(err)
	}
	line = strings.Join((*calls)[0], " ")
	for _, want := range []string{"-X PATCH", "repos/o/r/labels/CC:Needs-Decision", "color=" + l.Color, "description=" + l.Description} {
		if !strings.Contains(line, want) {
			t.Errorf("the restyle call %q is missing %q", line, want)
		}
	}
	if strings.Contains(line, "new_name") {
		t.Errorf("the restyle renamed the label: %q", line)
	}
}

// listingPage is the hundred GitHub's own first page holds, and what the
// paging fake truncates an unpaginated read to.
const listingPage = 100

// pagingGH stands a gh behind gh.Command that pages the way the real one
// does: with --paginate the whole listing comes back as one JSON array —
// gh joins a REST array endpoint's pages — and without it the read stops
// at the first hundred, exactly as GitHub's first page does. A reader that
// drops the flag therefore fails here rather than passing on a fixture
// that fits in one page (#264). items are the listing's JSON objects, in
// the order GitHub returns them; the recorded calls let a test assert the
// flag reached gh.
func pagingGH(t *testing.T, items []string) *[][]string {
	t.Helper()
	orig := gh.Command
	var calls [][]string
	gh.Command = func(_ string, args ...string) *exec.Cmd {
		calls = append(calls, args)
		page := items
		if !slices.Contains(args, "--paginate") && len(page) > listingPage {
			page = page[:listingPage]
		}
		return exec.Command("printf", "%s", "["+strings.Join(page, ",")+"]")
	}
	t.Cleanup(func() { gh.Command = orig })
	return &calls
}

// Comments walks the whole listing, in GitHub's oldest-first order. The
// capture is exact: latest-wins reads the newest verdict, so a milestone
// issue whose satisfied verdict landed past comment one hundred had
// `milestone close` refusing VERDICT_MISSING for a requirement QA had
// signed off (#264). The fixture is the 101-comment issue that capture
// asked for, carrying a superseded verdict on page one and the live one
// last.
func TestCommentsPaginatesInOrder(t *testing.T) {
	var raw []string
	for i := 1; i <= 101; i++ {
		body := fmt.Sprintf("comment %d", i)
		switch i {
		case 7:
			body = "**M15-R3 — not satisfied** the first pass"
		case 101:
			body = "**M15-R3 — satisfied** the re-run"
		}
		raw = append(raw, fmt.Sprintf(`{"body":%q,"html_url":"https://x/%d","user":{"login":"myorg-qa"}}`, body, i))
	}
	calls := pagingGH(t, raw)
	got, err := GitHub{}.Comments(IssueRef{Repo: "o/r", Number: 5})
	if err != nil {
		t.Fatalf("Comments: %v", err)
	}
	if len(got) != 101 {
		t.Fatalf("Comments returned %d of 101 comments — the listing stopped at a page boundary", len(got))
	}
	if got[0].Body != "comment 1" || got[len(got)-1].Body != "**M15-R3 — satisfied** the re-run" {
		t.Errorf("oldest-first order not preserved across pages: first %q, last %q", got[0].Body, got[len(got)-1].Body)
	}
	for i, c := range got {
		if c.Author != "myorg-qa" || c.URL != fmt.Sprintf("https://x/%d", i+1) {
			t.Fatalf("comment %d arrived out of order or half-mapped: %+v", i, c)
		}
	}
	// What the gate does with them: the newest verdict wins, which is only
	// true if the newest comment is in hand.
	latest := map[string]string{}
	for _, v := range ParseVerdicts(got) {
		latest[v.ID] = v.State
	}
	if latest["M15-R3"] != "satisfied" {
		t.Errorf("latest-wins verdict = %q, want satisfied — the newest verdict was dropped", latest["M15-R3"])
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %v", *calls)
	}
	line := strings.Join((*calls)[0], " ")
	for _, want := range []string{"--paginate", "repos/o/r/issues/5/comments?per_page=100"} {
		if !strings.Contains(line, want) {
			t.Errorf("the comments call %q is missing %q", line, want)
		}
	}
}

// When a comment was posted is what tells task finish --wait that it is new.
func TestCommentsCarryWhenTheyWerePosted(t *testing.T) {
	recordGH(t, `[{"body":"b","html_url":"u","created_at":"2026-01-02T03:04:05Z","user":{"login":"alice"}}]`)
	got, err := GitHub{}.Comments(IssueRef{Repo: "o/r", Number: 5})
	if err != nil || len(got) != 1 || !got[0].Created.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("comments = %+v, err %v", got, err)
	}
}

// SubIssues walks the whole listing too: a milestone past a page of tasks
// must not read as having only its first hundred, or every gate counting
// tasks counts the wrong set.
func TestSubIssuesPaginates(t *testing.T) {
	var raw []string
	for i := 1; i <= 150; i++ {
		repo := "https://api.github.com/repos/o/r"
		if i == 150 {
			repo = "https://api.github.com/repos/o/spoke"
		}
		raw = append(raw, fmt.Sprintf(`{"number":%d,"repository_url":%q}`, i, repo))
	}
	calls := pagingGH(t, raw)
	got, err := GitHub{}.SubIssues(IssueRef{Repo: "o/r", Number: 5})
	if err != nil {
		t.Fatalf("SubIssues: %v", err)
	}
	if len(got) != 150 {
		t.Fatalf("SubIssues returned %d of 150 sub-issues", len(got))
	}
	if got[0] != (IssueRef{Repo: "o/r", Number: 1}) {
		t.Errorf("first sub-issue = %+v", got[0])
	}
	// The last one is on the second page, and in a spoke: both survive.
	if got[149] != (IssueRef{Repo: "o/spoke", Number: 150}) {
		t.Errorf("last sub-issue = %+v, want o/spoke#150", got[149])
	}
	if line := strings.Join((*calls)[0], " "); !strings.Contains(line, "--paginate") {
		t.Errorf("the sub-issue call %q is not paginated", line)
	}
}

// The milestone listing walks every page — the hundred-and-first milestone
// is not absent — and pull requests stay dropped wherever they fall. Its
// unpaginated sibling is RecentIssues, which wants the newest page and
// only that: the floor fallback of #195 would otherwise walk a repo's
// whole issue history for a number the first page already carries.
func TestMilestoneIssuesPaginateAndRecentIssuesDoesNot(t *testing.T) {
	var raw []string
	for i := 1; i <= 150; i++ {
		if i == 120 {
			raw = append(raw, fmt.Sprintf(`{"number":%d,"title":"a PR","pull_request":{}}`, i))
			continue
		}
		raw = append(raw, fmt.Sprintf(`{"number":%d,"title":"M%d"}`, i, i))
	}
	calls := pagingGH(t, raw)
	got, err := GitHub{}.MilestoneIssues("o/r")
	if err != nil {
		t.Fatalf("MilestoneIssues: %v", err)
	}
	if len(got) != 149 {
		t.Fatalf("MilestoneIssues returned %d of the 149 issues in a 150-row listing", len(got))
	}
	if got[len(got)-1].Ref.Number != 150 || got[len(got)-1].Title != "M150" {
		t.Errorf("last milestone = %+v, want #150", got[len(got)-1])
	}
	for _, g := range got {
		if g.Ref.Number == 120 {
			t.Error("a pull request on the second page reached the milestone listing")
		}
	}
	line := strings.Join((*calls)[0], " ")
	for _, want := range []string{"--paginate", "repos/o/r/issues?labels=cc:milestone&state=all&per_page=100"} {
		if !strings.Contains(line, want) {
			t.Errorf("the milestone listing call %q is missing %q", line, want)
		}
	}

	calls = pagingGH(t, raw)
	recent, err := GitHub{}.RecentIssues("o/r")
	if err != nil {
		t.Fatalf("RecentIssues: %v", err)
	}
	if len(recent) != listingPage {
		t.Errorf("RecentIssues read %d rows: it is the deliberate exception and reads the newest page only", len(recent))
	}
	if line := strings.Join((*calls)[0], " "); strings.Contains(line, "--paginate") {
		t.Errorf("RecentIssues paginated: %q", line)
	}
}

// The sweep keeps a branch that carries an open PR, so the PR listing it
// asks must be the whole one: a PR on page two is still a PR.
func TestOpenPRsForBranchPaginates(t *testing.T) {
	var raw []string
	for i := 1; i <= 150; i++ {
		raw = append(raw, fmt.Sprintf(`{"number":%d}`, i))
	}
	calls := pagingGH(t, raw)
	got, err := GitHub{}.OpenPRsForBranch("o/r", "task/8-x")
	if err != nil {
		t.Fatalf("OpenPRsForBranch: %v", err)
	}
	if len(got) != 150 || got[0] != 1 || got[149] != 150 {
		t.Fatalf("OpenPRsForBranch returned %d PRs (first %d, last %d)", len(got), got[0], got[len(got)-1])
	}
	line := strings.Join((*calls)[0], " ")
	for _, want := range []string{"--paginate", "head=o:task/8-x"} {
		if !strings.Contains(line, want) {
			t.Errorf("the pulls call %q is missing %q", line, want)
		}
	}
}

// ClosingReferences is what GitHub's own body parser made of a PR, and
// task finish names each one it did not expect (#303). The shape is the
// one PR #294 answers with: number, title, and the repository the issue
// lives in — a closing keyword can name another repo's issue, so the ref
// is built from nameWithOwner and never assumed to be the PR's own.
func TestClosingReferences(t *testing.T) {
	calls := recordGH(t, `{"data":{"repository":{"pullRequest":{"closingIssuesReferences":{"nodes":[
	  {"number":42,"title":"Let a solo operator satisfy the verdict gate","repository":{"nameWithOwner":"radiusred/gh-codecrew"}},
	  {"number":7,"title":"Elsewhere","repository":{"nameWithOwner":"radiusred/codecrew-www"}}]}}}}}`)
	got, err := (GitHub{}).ClosingReferences("radiusred/gh-codecrew", 294)
	if err != nil {
		t.Fatalf("ClosingReferences: %v", err)
	}
	want := []TitledIssue{
		{Ref: IssueRef{Repo: "radiusred/gh-codecrew", Number: 42}, Title: "Let a solo operator satisfy the verdict gate"},
		{Ref: IssueRef{Repo: "radiusred/codecrew-www", Number: 7}, Title: "Elsewhere"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ClosingReferences = %+v, want %+v", got, want)
	}
	line := strings.Join((*calls)[0], " ")
	for _, want := range []string{"api graphql", "closingIssuesReferences", "nameWithOwner", "owner=radiusred", "repo=gh-codecrew", "num=294"} {
		if !strings.Contains(line, want) {
			t.Errorf("the query call %q is missing %q", line, want)
		}
	}

	calls = recordGH(t, `{"data":{"repository":{"pullRequest":{"closingIssuesReferences":{"nodes":[]}}}}}`)
	if got, err := (GitHub{}).ClosingReferences("o/r", 1); err != nil || len(got) != 0 {
		t.Errorf("a PR that closes nothing = %v, %v", got, err)
	}
	if _, err := (GitHub{}).ClosingReferences("gh-codecrew", 294); err == nil {
		t.Error("a repo ref with no owner must refuse before the API call")
	}
	if len(*calls) != 1 {
		t.Errorf("the refusal reached the API: %v", *calls)
	}
}

// The merge is a request GitHub decides (#392): the REST merge endpoint,
// rebase, pinned to the head the gates read — never `gh pr merge`, whose
// client-side check refused a BLOCKED PR without asking, and never its
// --admin. The --bypass path makes the same request.
func TestMergeAsksGitHubsMergeEndpoint(t *testing.T) {
	for name, merge := range map[string]func(string, int, string) error{
		"MergePR":       GitHub{}.MergePR,
		"MergePRBypass": GitHub{}.MergePRBypass,
	} {
		calls := recordGH(t, `{"sha":"d1ff00d","merged":true,"message":"Pull Request successfully merged"}`)
		if err := merge("o/r", 9, "abc"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(*calls) != 1 {
			t.Fatalf("%s: calls = %v", name, *calls)
		}
		line := strings.Join((*calls)[0], " ")
		if line != "api -X PUT repos/o/r/pulls/9/merge -f merge_method=rebase -f sha=abc" {
			t.Errorf("%s asked gh %q", name, line)
		}
	}
	// A 200 that does not say merged is not a merge.
	recordGH(t, `{"merged":false,"message":"Merge already in progress"}`)
	if err := (GitHub{}).MergePR("o/r", 9, "abc"); err == nil || !strings.Contains(err.Error(), "Merge already in progress") {
		t.Errorf("merged:false = %v", err)
	}
}

// GitHub's refusal is reported in its own words: gh api prints the API's
// message on stderr and exits nonzero, and that message is the error.
func TestMergeRefusalIsGitHubsOwnMessage(t *testing.T) {
	msg := "gh: Repository rule violations found\n\nRequired status check \"Lint commit messages\" is expected. (HTTP 405)"
	orig := gh.Command
	gh.Command = func(_ string, args ...string) *exec.Cmd {
		return exec.Command("sh", "-c", `printf '{"message":"Repository rule violations found"}'; printf '%s' "$0" >&2; exit 1`, msg)
	}
	t.Cleanup(func() { gh.Command = orig })
	err := GitHub{}.MergePR("o/r", 9, "abc")
	if err == nil || !strings.Contains(err.Error(), msg) {
		t.Errorf("err = %v, want it to carry %q", err, msg)
	}
}

// The rules in force on a branch, read whole, with the contexts a
// required_status_checks rule names — the shape the endpoint returned for
// the organization ruleset #392 met.
func TestBranchRules(t *testing.T) {
	calls := recordGH(t, `[{"type":"pull_request","ruleset_source_type":"Organization","ruleset_id":1,"parameters":{"required_approving_review_count":0}},`+
		`{"type":"required_status_checks","ruleset_source_type":"Organization","ruleset_id":1,"parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"Lint commit messages","integration_id":15368},{"context":"test"}]}},`+
		`{"type":"deletion"}]`)
	rules, err := GitHub{}.BranchRules("o/r", "main")
	if err != nil {
		t.Fatal(err)
	}
	want := []BranchRule{{Type: "pull_request"}, {Type: "required_status_checks", Checks: []string{"Lint commit messages", "test"}}, {Type: "deletion"}}
	if len(rules) != len(want) {
		t.Fatalf("rules = %+v", rules)
	}
	for i := range want {
		if rules[i].Type != want[i].Type || !slices.Equal(rules[i].Checks, want[i].Checks) {
			t.Errorf("rule %d = %+v, want %+v", i, rules[i], want[i])
		}
	}
	line := strings.Join((*calls)[0], " ")
	for _, w := range []string{"--paginate", "repos/o/r/rules/branches/main"} {
		if !strings.Contains(line, w) {
			t.Errorf("the rules call %q is missing %q", line, w)
		}
	}
}

// Both kinds of report count: check runs by name and commit statuses by
// context, each listing walked whole, each name once.
func TestReportedChecks(t *testing.T) {
	calls := recordGH(t, "Lint commit messages\ntest\n")
	names, err := GitHub{}.ReportedChecks("o/r", "abc")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"Lint commit messages", "test"}) {
		t.Errorf("names = %q", names)
	}
	if len(*calls) != 2 {
		t.Fatalf("calls = %v", *calls)
	}
	for i, w := range []string{"repos/o/r/commits/abc/check-runs", "repos/o/r/commits/abc/statuses"} {
		line := strings.Join((*calls)[i], " ")
		if !strings.Contains(line, w) || !strings.Contains(line, "--paginate") || !strings.Contains(line, "--jq") {
			t.Errorf("call %d = %q, want a paginated %s read", i, line, w)
		}
	}
}

// The newest pull requests into a base, closed ones included, newest
// first, as many as asked for.
func TestRecentPRHeads(t *testing.T) {
	calls := recordGH(t, `[{"number":3,"head":{"sha":"c3"}},{"number":2,"head":{"sha":"b2"}}]`)
	heads, err := GitHub{}.RecentPRHeads("o/r", "main", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(heads, []string{"c3", "b2"}) {
		t.Errorf("heads = %q", heads)
	}
	line := strings.Join((*calls)[0], " ")
	for _, w := range []string{"repos/o/r/pulls?", "state=all", "base=main", "direction=desc", "per_page=3"} {
		if !strings.Contains(line, w) {
			t.Errorf("the listing call %q is missing %q", line, w)
		}
	}
}

// The workflow listing, every page of it, each workflow's path and state —
// the GitHub-managed ones included, which the caller tells apart by path.
func TestWorkflows(t *testing.T) {
	calls := recordGH(t, ".github/workflows/ci.yml\tactive\ndynamic/pages/pages-build-deployment\tactive\n.github/workflows/old.yml\tdisabled_manually\n")
	flows, err := GitHub{}.Workflows("o/r")
	if err != nil {
		t.Fatal(err)
	}
	want := []Workflow{{".github/workflows/ci.yml", "active"}, {"dynamic/pages/pages-build-deployment", "active"}, {".github/workflows/old.yml", "disabled_manually"}}
	if !slices.Equal(flows, want) {
		t.Errorf("Workflows = %+v, want %+v", flows, want)
	}
	line := strings.Join((*calls)[0], " ")
	for _, w := range []string{"--paginate", "repos/o/r/actions/workflows", "--jq", ".workflows[]"} {
		if !strings.Contains(line, w) {
			t.Errorf("the listing call %q is missing %q", line, w)
		}
	}
}

// A repository with no workflow answers an empty listing, which is no
// workflow — not an error.
func TestWorkflowsNone(t *testing.T) {
	recordGH(t, "")
	flows, err := GitHub{}.Workflows("o/r")
	if err != nil || len(flows) != 0 {
		t.Errorf("Workflows = %+v, %v; want none and no error", flows, err)
	}
}

// PRInfo sorts approvals by the commit they were made on: only an approval
// of the current head is in ApprovedBy, and only a login's latest verdict is
// read (M25-R5). The JSON is the shape gh's `reviews` field prints.
func TestPRInfoSortsApprovalsByHead(t *testing.T) {
	review := func(login, state, commit string) string {
		return fmt.Sprintf(`{"author":{"login":%q},"state":%q,"commit":{"oid":%q}}`, login, state, commit)
	}
	for _, tc := range []struct {
		name            string
		reviews         []string
		approved, stale string
	}{
		{"on the head", []string{review("r", "APPROVED", "abc")}, "[r]", "[]"},
		{"on an earlier commit", []string{review("r", "APPROVED", "0ld")}, "[]", "[{r 0ld}]"},
		{"renewed on the head", []string{review("r", "APPROVED", "0ld"), review("r", "APPROVED", "abc")}, "[r]", "[]"},
		{"withdrawn on the head", []string{review("r", "APPROVED", "0ld"), review("r", "CHANGES_REQUESTED", "abc")}, "[]", "[]"},
		{"dismissed", []string{review("r", "DISMISSED", "0ld")}, "[]", "[]"},
		{"a comment changes nothing", []string{review("r", "APPROVED", "0ld"), review("r", "COMMENTED", "abc")}, "[]", "[{r 0ld}]"},
		{"no commit named", []string{review("r", "APPROVED", "")}, "[]", "[{r }]"},
	} {
		fakeGH(t, "", `GH_HELPER_CHECKS_JSON=[{"bucket":"pass"}]`, "GH_HELPER_REVIEWS_JSON=["+strings.Join(tc.reviews, ",")+"]")
		pr, err := GitHub{}.PRInfo("o/r", 9)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := fmt.Sprint(pr.ApprovedBy); got != tc.approved {
			t.Errorf("%s: ApprovedBy = %s, want %s", tc.name, got, tc.approved)
		}
		if got := fmt.Sprint(pr.StaleApprovals); got != tc.stale {
			t.Errorf("%s: StaleApprovals = %s, want %s", tc.name, got, tc.stale)
		}
	}
}

func TestSaysItCloses(t *testing.T) {
	task := IssueRef{Repo: "o/r", Number: 12}
	for body, want := range map[string]bool{
		"Closes #12":                           true,
		"this fixes: #12 too":                  true,
		"RESOLVED o/r#12":                      true,
		"Fix https://github.com/o/r/issues/12": true,
		"Intro.\r\n\r\nCloses #12\r\n":         true,
		"fix: the parser (#12)":                false,
		"closes #123":                          false,
		"closes other/repo#12":                 false,
		"encloses #12":                         false,
		"Part of #12":                          false,
		"`Closes #12`":                         false,
	} {
		if got := SaysItCloses(body, task); got != want {
			t.Errorf("SaysItCloses(%q) = %v, want %v", body, got, want)
		}
	}
}

// The listing is walked whole: the PR being looked for may be the oldest.
func TestOpenPRsPaginates(t *testing.T) {
	items := make([]string, 101)
	for i := range items {
		items[i] = fmt.Sprintf(`{"number":%d,"body":null,"base":{"ref":"main"}}`, i+1)
	}
	items[100] = `{"number":101,"body":"Closes #7","base":{"ref":"release/1"}}`
	calls := pagingGH(t, items)
	prs, err := GitHub{}.OpenPRs("o/r")
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 101 || prs[100] != (OpenPR{Number: 101, BaseRef: "release/1", Body: "Closes #7"}) {
		t.Errorf("%d PRs, last %+v", len(prs), prs[len(prs)-1])
	}
	if line := strings.Join((*calls)[0], " "); !strings.Contains(line, "repos/o/r/pulls?state=open") {
		t.Errorf("call = %q", line)
	}
}

// A failed check is reported as failed whatever is still running beside it:
// task finish --wait stops at it rather than waiting out the rest (#453).
func TestPRInfoReportsAFailureBesideARunningCheck(t *testing.T) {
	for body, want := range map[string]bool{
		`[{"bucket":"fail"},{"bucket":"pending"}]`:   true,
		`[{"bucket":"pending"},{"bucket":"cancel"}]`: true,
		`[{"bucket":"pass"},{"bucket":"pending"}]`:   false,
		`[{"bucket":"pass"},{"bucket":"skipping"}]`:  false,
	} {
		fakeGH(t, "", "GH_HELPER_CHECKS_JSON="+body)
		pr, err := GitHub{}.PRInfo("o/r", 9)
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if pr.ChecksFailed != want {
			t.Errorf("%s: ChecksFailed = %v, want %v", body, pr.ChecksFailed, want)
		}
	}
}
