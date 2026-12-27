package tracker

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/radiusred/gh-codecrew/internal/gh"
)

func TestPRTextPartOf(t *testing.T) {
	task := IssueRef{Repo: "o/r", Number: 12}
	for body, want := range map[string]bool{
		"Part of #12":                              true,
		"Intro.\r\n\r\nPart of #12.\r\n":           true,
		"- part of: o/r#12":                        true,
		"**Part of #12**, the first half":          true,
		"Part of https://github.com/o/r/issues/12": true,
		"Part of #11\nPart of #12":                 true,
		"Part of #123":                             false,
		"Part of other/repo#12":                    false,
		"Part of https://github.com/x/y/issues/12": false,
		"This is part of #12":                      false,
		"See #12":                                  false,
		"`Part of #12`":                            false,
		"```\nPart of #12\n```":                    false,
		"":                                         false,
	} {
		if got := (PRText{Body: body}).PartOf(task); got != want {
			t.Errorf("PartOf(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestPRTextCloses(t *testing.T) {
	task := IssueRef{Repo: "o/r", Number: 12}
	for text, want := range map[string]bool{
		"Closes #12":          true,
		"this fixes: #12 too": true,
		"RESOLVED o/r#12":     true,
		"closes O/R#12":       true,
		"fixes http://www.github.com/o/r/pull/12": true,
		"closes GH-12":                         true,
		"a wrapped line that closes\n#12":      true,
		"Fix https://github.com/o/r/issues/12": true,
		"fix: the parser (#12)":                false,
		"closes #123":                          false,
		"closes other/repo#12":                 false,
		"encloses #12":                         false,
		"Part of #12":                          false,
	} {
		if got := slices.ContainsFunc((PRText{Body: text}).Closes(task.Repo), task.Same); got != want {
			t.Errorf("body %q: Closes = %v, want %v", text, got, want)
		}
		if got := slices.ContainsFunc((PRText{Commits: []string{"feat: a", "feat: b\n\n" + text}}).Closes(task.Repo), task.Same); got != want {
			t.Errorf("commit %q: Closes = %v, want %v", text, got, want)
		}
	}
	// Code in a body is content; GitHub reads a commit message as plain text.
	quoted := "`Closes #12`"
	if (PRText{Body: quoted}).Closes(task.Repo) != nil {
		t.Error("a quoted example in the body closes nothing")
	}
	if (PRText{Commits: []string{"feat: a\n\nCloses #12 `now`"}}).Closes(task.Repo) == nil {
		t.Error("a commit message is not read as Markdown")
	}
}

// prTextGH answers the pull request with view and its commits with listed
// messages.
func prTextGH(t *testing.T, view string, messages []string) *[]string {
	t.Helper()
	orig := gh.Command
	t.Cleanup(func() { gh.Command = orig })
	var calls []string
	gh.Command = func(_ string, args ...string) *exec.Cmd {
		calls = append(calls, strings.Join(args, " "))
		if !strings.Contains(args[len(args)-1], "/commits") {
			return exec.Command("printf", "%s", view)
		}
		var items []string
		for _, m := range messages {
			items = append(items, fmt.Sprintf(`{"commit":{"message":%q}}`, m))
		}
		return exec.Command("printf", "%s", "["+strings.Join(items, ",")+"]")
	}
	return &calls
}

func TestPRTextReadsBodyAndCommits(t *testing.T) {
	calls := prTextGH(t, `{"body":"Part of #12","merged":true,"commits":2}`, []string{"feat: a\n\nCloses #12", "feat: b"})
	text, err := GitHub{}.PRText("o/r", 9)
	if err != nil {
		t.Fatal(err)
	}
	if text.Body != "Part of #12" || !text.Merged || text.Truncated || !slices.Equal(text.Commits, []string{"feat: a\n\nCloses #12", "feat: b"}) {
		t.Errorf("text = %+v", text)
	}
	if want := []string{"api repos/o/r/pulls/9", "api --paginate repos/o/r/pulls/9/commits?per_page=100"}; !slices.Equal(*calls, want) {
		t.Errorf("calls = %q, want %q", *calls, want)
	}
}

// GitHub ends the list at 250 commits, and a list that ends there is not
// known to be whole, whatever count comes with it.
func TestPRTextSaysWhenCommitsAreMissing(t *testing.T) {
	for _, tc := range []struct {
		listed, count int
		want          bool
	}{{249, 249, false}, {250, 250, true}, {250, 251, true}, {3, 4, true}} {
		prTextGH(t, fmt.Sprintf(`{"commits":%d}`, tc.count), slices.Repeat([]string{"feat: a"}, tc.listed))
		text, err := GitHub{}.PRText("o/r", 9)
		if err != nil || text.Truncated != tc.want {
			t.Errorf("%d of %d: truncated %v, err %v", tc.listed, tc.count, text.Truncated, err)
		}
	}
}

func TestMergedPiecesReadsTheVerbsOwnRecord(t *testing.T) {
	task := IssueRef{Repo: "o/r", Number: 12}
	comments := []Comment{
		{Body: StartRecord("cody[bot]")},
		{Body: PieceRecord(IssueRef{Repo: "o/r", Number: 20}, "abc1234", "cody[bot]")},
		{Body: PieceRecord(IssueRef{Repo: "o/r", Number: 15}, "", "cody[bot]")},
		{Body: PieceRecord(IssueRef{Repo: "o/r", Number: 20}, "abc1234", "cody[bot]")},
		{Body: PieceRecord(IssueRef{Repo: "other/r", Number: 16}, "", "cody[bot]")},
		{Body: "`**Partial PR merged:** o/r#17`"},
		{Body: "The **Partial PR merged:** o/r#18 form"},
	}
	if got := MergedPieces(comments, task); !slices.Equal(got, []int{20, 15}) {
		t.Errorf("pieces = %v, want [20 15]", got)
	}
}
