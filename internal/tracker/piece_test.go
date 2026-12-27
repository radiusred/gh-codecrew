package tracker

import (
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
		"Closes #12":                           true,
		"this fixes: #12 too":                  true,
		"RESOLVED o/r#12":                      true,
		"closes GH-12":                         true,
		"a wrapped line that closes\n#12":      true,
		"Fix https://github.com/o/r/issues/12": true,
		"fix: the parser (#12)":                false,
		"closes #123":                          false,
		"closes other/repo#12":                 false,
		"encloses #12":                         false,
		"Part of #12":                          false,
	} {
		if got := (PRText{Body: text}).Closes(task); got != want {
			t.Errorf("body %q: Closes = %v, want %v", text, got, want)
		}
		if got := (PRText{Commits: []string{"feat: a", "feat: b\n\n" + text}}).Closes(task); got != want {
			t.Errorf("commit %q: Closes = %v, want %v", text, got, want)
		}
	}
	// Code in a body is content; GitHub reads a commit message as plain text.
	quoted := "`Closes #12`"
	if (PRText{Body: quoted}).Closes(task) {
		t.Error("a quoted example in the body closes nothing")
	}
	if !(PRText{Commits: []string{"feat: a\n\nCloses #12 `now`"}}).Closes(task) {
		t.Error("a commit message is not read as Markdown")
	}
}

func TestPRTextReadsBodyAndCommits(t *testing.T) {
	orig := gh.Command
	t.Cleanup(func() { gh.Command = orig })
	var calls []string
	gh.Command = func(_ string, args ...string) *exec.Cmd {
		calls = append(calls, strings.Join(args, " "))
		out := `{"body":"Part of #12"}`
		if args[0] == "api" {
			out = `[{"commit":{"message":"feat: a\n\nCloses #12"}},{"commit":{"message":"feat: b"}}]`
		}
		return exec.Command("printf", "%s", out)
	}
	text, err := GitHub{}.PRText("o/r", 9)
	if err != nil {
		t.Fatal(err)
	}
	if text.Body != "Part of #12" || !slices.Equal(text.Commits, []string{"feat: a\n\nCloses #12", "feat: b"}) {
		t.Errorf("text = %+v", text)
	}
	if want := []string{"pr view 9 --repo o/r --json body", "api --paginate repos/o/r/pulls/9/commits?per_page=100"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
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
