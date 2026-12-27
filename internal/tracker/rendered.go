package tracker

import (
	"html"
	"regexp"
	"strings"
)

// codeMark stands in shownText for what is not plain text: it is neither a
// space nor part of a word or a reference, so no reader takes what is on its
// two sides together, nor what follows it for the start of a line.
const codeMark = "\uFFFC"

// htmlToken is a comment, a tag — its slash and its name are the groups — or
// a run of text.
var htmlToken = regexp.MustCompile(`(?s)<!--.*?-->|<(/?)([a-zA-Z][\w-]*)(?:"[^"]*"|'[^']*'|[^>"'])*>|[^<]+|<`)

// shownText reads the plain text out of the HTML GitHub renders a body to,
// line by line as it is shown. What Markdown makes of a body — a code span
// over several lines, a fence inside a comment — is GitHub's to say, and
// this has only its answer to read (#479).
//
// Code and images are a codeMark. So is the start of each line of a quote, a
// heading, a table cell or struck text: the text is there to read, but the
// author did not start a plain line with it.
func shownText(rendered string) string {
	var out strings.Builder
	code, set := 0, 0 // how deep in code, and in what sets a line apart
	newline := func() {
		out.WriteString("\n")
		if set > 0 {
			out.WriteString(codeMark)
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
			if code > 0 || strings.HasPrefix(m[0], "<!--") {
				continue
			}
			for i, line := range strings.Split(html.UnescapeString(m[0]), "\n") {
				if i > 0 {
					newline()
				}
				out.WriteString(line)
			}
		case "code", "pre":
			depth(&code)
			out.WriteString(codeMark)
		case "img", "input", "picture", "video":
			out.WriteString(codeMark)
		case "del", "s", "strike":
			depth(&set)
			out.WriteString(codeMark)
		case "blockquote", "td", "th", "h1", "h2", "h3", "h4", "h5", "h6":
			depth(&set)
			newline()
		case "br", "p", "div", "ul", "ol", "li", "dl", "dt", "dd", "table", "tr", "details", "summary", "section", "hr":
			newline()
		}
	}
	return out.String()
}
