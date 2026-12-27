package tracker

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/radiusred/gh-codecrew/internal/gh"
)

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
		"closes, as #12 does":                  false,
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
	quoted := "<p><code>Closes #12</code></p>"
	if (PRText{Body: shownText(quoted)}).Closes(task.Repo) != nil {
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
	calls := prTextGH(t, `{"body":"Part of #12","body_html":"<p>Part of <a href=\"https://github.com/o/new/issues/12\">#12</a></p>","merged":true,"commits":2,"base":{"repo":{"full_name":"o/new"}}}`, []string{"feat: a\n\nCloses #12", "feat: b"})
	text, err := GitHub{}.PRText("o/r", 9)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(text.Parts, []IssueRef{{Repo: "o/new", Number: 12}}) || text.Body != "\nPart of #12\n" || !text.Merged || text.Truncated || !slices.Equal(text.Commits, []string{"feat: a\n\nCloses #12", "feat: b"}) {
		t.Errorf("text = %+v", text)
	}
	if want := []string{"api -H Accept: application/vnd.github.full+json repos/o/r/pulls/9", "api --paginate repos/o/r/pulls/9/commits?per_page=100"}; !slices.Equal(*calls, want) {
		t.Errorf("calls = %q, want %q", *calls, want)
	}
}

// A body that came without its rendering says nothing about what it links.
func TestPRTextNeedsTheRenderedBody(t *testing.T) {
	prTextGH(t, `{"body":"Part of #12"}`, nil)
	if text, err := (GitHub{}).PRText("o/r", 9); err == nil {
		t.Errorf("text = %+v", text)
	}
	prTextGH(t, `{"body":null,"body_html":null}`, nil)
	if text, err := (GitHub{}).PRText("o/r", 9); err != nil || text.Body != "" {
		t.Errorf("no body: %+v, err %v", text, err)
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

// What GitHub itself renders each body to, as its Markdown endpoint returned
// it: the line has to start a line of plain text there.
func TestPartOfInWhatGitHubShows(t *testing.T) {
	var cases []struct {
		Name, Markdown, HTML string
		PartOf               bool
	}
	data, err := os.ReadFile("testdata/rendered.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, err %v", len(cases), err)
	}
	task := IssueRef{Repo: "radiusred/gh-codecrew", Number: 475}
	for _, tc := range cases {
		text := PRText{Parts: partsOf(tc.HTML, "https://github.com/radiusred/gh-codecrew/pull/480", task.Repo), Body: shownText(tc.HTML)}
		if got := text.PartOf(task); got != tc.PartOf {
			t.Errorf("%s: PartOf(%q) = %v", tc.Name, tc.Markdown, got)
		}
		if got := text.Closes(task.Repo) != nil; got != (tc.Name == "closes") {
			t.Errorf("%s: %q closes: %v", tc.Name, tc.Markdown, got)
		}
	}
}

func TestShownText(t *testing.T) {
	for in, want := range map[string]string{
		"":                                   "",
		`<a title="a > b">x</a> &lt;b&gt; <`: "x <b> <",
		"<p>a<br>\nb</p>":                    "\na\n\nb\n",
		"<pre><code>a\n</code></pre>b":       strings.Repeat(codeMark, 4) + "b",
		"a <!-- <code> --> b":                "a  b",
		"</code>a":                           codeMark + "a",
	} {
		if got := shownText(in); got != want {
			t.Errorf("shownText(%q) = %q, want %q", in, got, want)
		}
	}
}

// Where a link leads is read from the pull request's own page, under the
// name GitHub gives the repository, and only an address on GitHub counts.
func TestPartsOfFollowsTheLink(t *testing.T) {
	task := IssueRef{Repo: "o/r", Number: 12}
	for href, want := range map[string]bool{
		"https://github.com/o/r/issues/12":              true,
		"https://github.com/O/R/pull/12":                true,
		"https://github.com/o/r/pull/12#issuecomment-1": true,
		"/o/r/issues/12":                                true,
		"../issues/12":                                  true,
		"issues/12":                                     false,
		"/o/r/issues/12/../13":                          false,
		"/o/r/issues/12/edit":                           false,
		"/o/other/issues/12":                            false,
		"https://example.com/o/r/issues/12":             false,
		"https://github.com.example.com/o/r/issues/12":  false,
		"javascript://github.com/o/r/issues/12":         false,
		"%zz":                                           false,
		"":                                              false,
	} {
		body := `<p>Part of <a class="x" href="` + href + `">#12</a></p>`
		if got := slices.Equal(partsOf(body, "https://github.com/o/r/pull/9", "o/r"), []IssueRef{task}); got != want {
			t.Errorf("%q: %v, want %v", href, got, want)
		}
	}
	for _, body := range []string{
		"<p>Part of ", `<p>Part of <a href="/o/r/issues/12">`, `<p>Part of <a>#12</a></p>`, "</p></p>Part of #12",
		`<p>Part of <a href="/o/r/issues/12"></a></p>`, `<p><img>Part of <a href="/o/r/issues/12">#12</a></p>`,
		`<p>Part of <a href="/o/r/issues/12">#12<br>and more</a></p>`,
		`<section><p>Part of <a href="/o/r/issues/12">#12</a></p></section>`,
	} {
		if got := partsOf(body, "https://github.com/o/r/pull/9", "o/r"); got != nil {
			t.Errorf("%q: %v", body, got)
		}
	}
}

// Every place a person writes on a pull request, and what is left out of it.
func TestDiscussionReadsEveryPlaceAPersonWrites(t *testing.T) {
	orig := gh.Command
	t.Cleanup(func() { gh.Command = orig })
	user := `"user":{"login":"davison"}`
	page := func(more bool, reviews ...string) string {
		return fmt.Sprintf(`{"data":{"repository":{"pullRequest":{"reviews":{"nodes":[%s],"pageInfo":{"hasNextPage":%v,"endCursor":"next"}}}}}}`, strings.Join(reviews, ","), more)
	}
	review := func(n int, state, body string) string {
		return fmt.Sprintf(`{"state":%q,"body":%q,"url":"review-%d","submittedAt":"2026-01-0%dT00:00:00Z","lastEditedAt":null,"author":{"__typename":"User","login":"davison"}}`, state, body, n, n)
	}
	answers := map[string]string{
		"api --paginate repos/o/r/issues/9/comments?per_page=100": `[{"body":"said","html_url":"conversation","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z",` + user + `}]`,
		"reviews": page(true,
			review(1, "COMMENTED", "reopen this\r\nplease"),
			review(2, "COMMENTED", ""),
			review(3, "CHANGES_REQUESTED", "no"),
			review(4, "CHANGES_REQUESTED", ""),
			review(5, "APPROVED", "yes, but")),
		"reviews after=next": page(false,
			review(6, "APPROVED", ""),
			review(7, "DISMISSED", "it said this"),
			review(8, "DISMISSED", " "),
			`{"state":"PENDING","body":"a draft","url":"review-9","submittedAt":null,"author":{"__typename":"User","login":"davison"}}`,
			`{"state":"COMMENTED","body":"x","url":"review-app","submittedAt":"2026-01-01T00:00:00Z","lastEditedAt":"2026-01-02T00:00:00Z","author":{"__typename":"Bot","login":"codecov"}}`),
		"api --paginate repos/o/r/pulls/9/comments?per_page=100": `[{"body":"here","html_url":"inline","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z",` + user + `},{"body":"and here","html_url":"reply","created_at":"2026-01-01T00:00:00Z","in_reply_to_id":1,` + user + `}]`,
	}
	fail := ""
	gh.Command = func(_ string, args ...string) *exec.Cmd {
		line := strings.Join(args, " ")
		if args[1] == "graphql" {
			line = "reviews"
			if last := args[len(args)-1]; strings.HasPrefix(last, "after=") {
				line += " " + last
			}
		}
		if answers[line] == "" || line == fail {
			return exec.Command("false")
		}
		return exec.Command("printf", "%s", answers[line])
	}
	pr := IssueRef{Repo: "o/r", Number: 9}
	said, err := GitHub{}.Discussion(pr)
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, c := range said {
		urls = append(urls, c.URL)
		if (c.Author != "davison") != (c.URL == "review-app") || c.Created.IsZero() {
			t.Errorf("%s: %+v", c.URL, c)
		}
	}
	if want := []string{"conversation", "review-1", "review-2", "review-3", "review-4", "review-5", "review-7", "review-app", "inline", "reply"}; !slices.Equal(urls, want) {
		t.Fatalf("read %q, want %q", urls, want)
	}
	if said[1].Body != "reopen this\nplease" || said[1].Created.Day() != 1 || said[3].Created.Day() != 3 {
		t.Errorf("reviews = %+v", said[1:4])
	}
	if app := said[7]; app.Author != "codecov[bot]" || app.Updated.Day() != 2 {
		t.Errorf("the App's review = %+v", app)
	}
	if said[0].Updated.Year() != 2026 || said[8].Updated.Year() != 2026 {
		t.Errorf("edits not read: %+v, %+v", said[0], said[8])
	}
	// One place that cannot be read is not silence there.
	for fail = range answers {
		if _, err := (GitHub{}).Discussion(pr); err == nil {
			t.Errorf("%s failed, and the discussion passed for whole", fail)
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
