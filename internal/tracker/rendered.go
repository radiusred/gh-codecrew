package tracker

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// codeMark stands in shownText for what is not plain text: it is neither a
// space nor part of a word or a reference, so no reader takes what is on its
// two sides together, nor what follows it for the start of a line.
const codeMark = "\uFFFC"

// htmlToken is a comment, a tag — its slash and its name are the groups — or
// a run of text.
var htmlToken = regexp.MustCompile(`(?s)<!--.*?-->|<(/?)([a-zA-Z][\w-]*)(?:"[^"]*"|'[^']*'|[^>"'])*>|[^<]+|<`)

var (
	hrefAttr  = regexp.MustCompile(`\shref="([^"]*)"`)
	classAttr = regexp.MustCompile(`\sclass="([^"]*)"`)
	anyRef    = regexp.MustCompile(issueRefText)
	issuePage = regexp.MustCompile(`^https?://(?:www\.)?github\.com/([\w.-]+/[\w.-]+)/(?:issues|pull)/(\d+)(?:[/?#].*)?$`)
)

// shownText reads the plain text out of the HTML GitHub renders a body in
// repo to, line by line as it is shown. What Markdown makes of a body — a
// code span over several lines, a fence inside a comment — is GitHub's to
// say, and this has only its answer to read (#479).
//
// A line starts at a break or at the edge of a block, and nowhere else: a
// newline in the HTML is shown as a space. Code, formulas and images are a
// codeMark. So is the start of each line of a quote, an alert, a heading, a
// table cell or struck text: the text is there to read, but the author did
// not start a plain line with it. A link is text when what it says is the
// issue it leads to, and between two codeMarks when it is not.
func shownText(rendered, repo string) string {
	var out []byte
	write := func(s string) { out = append(out, s...) }
	code, set := 0, 0 // how deep in code, and in what sets a line apart
	var divs []bool   // the open divs, true for an alert
	link, href := -1, ""
	newline := func() {
		write("\n")
		if set > 0 {
			write(codeMark)
		}
	}
	for _, m := range htmlToken.FindAllStringSubmatch(rendered, -1) {
		closing, tag := m[1] != "", strings.ToLower(m[2])
		depth := func(n *int) {
			if closing {
				*n = max(0, *n-1)
			} else {
				*n++
			}
		}
		switch tag {
		case "":
			if code == 0 && !strings.HasPrefix(m[0], "<!--") {
				write(html.UnescapeString(strings.NewReplacer("\r", " ", "\n", " ").Replace(m[0])))
			}
		case "a":
			if !closing {
				link, href = len(out), attr(hrefAttr, m[0])
			} else if link >= 0 {
				if label := string(out[link:]); !namesItsPage(label, href, repo) {
					out = out[:link]
					write(codeMark + label + codeMark)
				}
				link = -1
			}
		case "code", "pre", "kbd", "samp", "tt", "math-renderer", "svg":
			depth(&code)
			write(codeMark)
		case "img", "input", "picture", "video":
			write(codeMark)
		case "del", "s", "strike", "q":
			depth(&set)
			write(codeMark)
		case "div":
			if !closing {
				alert := strings.Contains(attr(classAttr, m[0]), "markdown-alert")
				if divs = append(divs, alert); alert {
					set++
				}
			} else if last := len(divs) - 1; last >= 0 {
				if divs[last] {
					set = max(0, set-1)
				}
				divs = divs[:last]
			}
			newline()
		case "blockquote", "td", "th", "h1", "h2", "h3", "h4", "h5", "h6":
			depth(&set)
			newline()
		case "br", "p", "ul", "ol", "li", "dl", "dt", "dd", "table", "tr", "details", "summary", "section", "hr":
			newline()
		}
	}
	return string(out)
}

func attr(pattern *regexp.Regexp, tag string) string {
	if m := pattern.FindStringSubmatch(tag); m != nil {
		return html.UnescapeString(m[1])
	}
	return ""
}

// namesItsPage reports whether a link's label names an issue, and only the
// one the link leads to. `[#12](…/issues/13)` says one thing and is another.
func namesItsPage(label, href, repo string) bool {
	m := issuePage.FindStringSubmatch(href)
	if m == nil {
		return false
	}
	n, err := strconv.Atoi(m[2])
	page := IssueRef{Repo: m[1], Number: n}
	refs := refsAfter(anyRef, label, repo)
	return err == nil && len(refs) > 0 && !slices.ContainsFunc(refs, func(r IssueRef) bool { return !r.Same(page) })
}
