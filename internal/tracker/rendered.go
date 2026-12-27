package tracker

import (
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// What Markdown makes of a pull request's body — a code span over several
// lines, a fence inside a comment, a link that says one thing and leads to
// another — is GitHub's to say. The two readers here take the HTML it renders
// the body to, and nothing else (#479).

// htmlToken is a comment, a tag — its slash and its name are the groups — or
// a run of text.
var htmlToken = regexp.MustCompile(`(?s)<!--.*?-->|<(/?)([a-zA-Z][\w-]*)(?:"[^"]*"|'[^']*'|[^>"'])*>|[^<]+|<`)

type token struct {
	raw     string
	tag     string // empty for text
	closing bool
}

func tokens(rendered string) []token {
	var all []token
	for _, m := range htmlToken.FindAllStringSubmatch(rendered, -1) {
		if !strings.HasPrefix(m[0], "<!--") {
			all = append(all, token{raw: m[0], tag: strings.ToLower(m[2]), closing: m[1] != ""})
		}
	}
	return all
}

var (
	hrefAttr   = regexp.MustCompile(`\shref="([^"]*)"`)
	alertClass = regexp.MustCompile(`\sclass="[^"]*\bmarkdown-alert\b`)
	partOfText = regexp.MustCompile(`(?i)^[ \t\r\n]*part of[ \t\r\n]+$`)
	wholeRef   = regexp.MustCompile(`^` + issueRefText + `$`)
	issuePath  = regexp.MustCompile(`^/([\w.-]+/[\w.-]+)/(?:issues|pull)/(\d+)/?$`)
)

// partsOf lists the issues a rendered body says it is part of. There is one
// form, and whatever else a body holds is no link: a line that starts with
// the plain text `Part of `, followed directly by a link whose whole text is
// a reference to the issue it leads to. A line starts at the edge of a
// paragraph, a div or a list item, or at a break, with nothing around it but
// those. page is the pull request's address, which a relative link starts
// from, and repo its repository, which a bare number is in.
func partsOf(rendered, page, repo string) []IssueRef {
	base, err := url.Parse(page)
	if err != nil {
		return nil
	}
	plain := []string{"p", "div", "ul", "ol", "li"}
	var parts []IssueRef
	var open []string // the elements around the token
	starts := true    // nothing has been shown on this line yet
	all := tokens(rendered)
	for i, t := range all {
		switch {
		case t.tag == "":
			if strings.Trim(t.raw, " \t\r\n") == "" {
				continue
			}
			around := slices.ContainsFunc(open, func(tag string) bool { return !slices.Contains(plain, tag) })
			if starts && !around && partOfText.MatchString(t.raw) && i+3 < len(all) {
				if ref, ok := linkedRef(all[i+1:i+4], base, repo); ok {
					parts = append(parts, ref)
				}
			}
			starts = false
		case t.tag == "br":
			starts = true
		case t.tag == "img" || t.tag == "input" || t.tag == "hr":
			starts = false // and none of them is ever closed
		default:
			starts = slices.Contains(plain, t.tag)
			if !t.closing {
				tag := t.tag
				if alertClass.MatchString(t.raw) {
					tag = "alert"
				}
				open = append(open, tag)
			} else if len(open) > 0 {
				open = open[:len(open)-1]
			}
		}
	}
	return parts
}

// linkedRef reads a link, its text and its end as a reference to an issue:
// the text is one, whole, and the link leads to that issue.
func linkedRef(link []token, base *url.URL, repo string) (IssueRef, bool) {
	href := hrefAttr.FindStringSubmatch(link[0].raw)
	if link[0].tag != "a" || link[0].closing || href == nil || link[1].tag != "" || link[2].tag != "a" || !link[2].closing {
		return IssueRef{}, false
	}
	to, err := base.Parse(html.UnescapeString(href[1]))
	if err != nil || to.Scheme != "https" && to.Scheme != "http" || to.Host != "github.com" && to.Host != "www.github.com" {
		return IssueRef{}, false
	}
	m := issuePath.FindStringSubmatch(to.Path)
	named := refsAfter(wholeRef, html.UnescapeString(link[1].raw), repo)
	if m == nil || len(named) != 1 {
		return IssueRef{}, false
	}
	n, err := strconv.Atoi(m[2])
	return named[0], err == nil && named[0].Same(IssueRef{Repo: m[1], Number: n})
}

// codeMark stands for code in shownText: it is neither a space nor part of a
// word, so nothing reads across it.
const codeMark = "\uFFFC"

// shownText is the text of a rendered body without its code, for the closing
// keywords in it. It is generous: a keyword it finds that GitHub would not
// act on refuses a partial pull request, and the author rewords it.
func shownText(rendered string) string {
	var out strings.Builder
	code := 0
	for _, t := range tokens(rendered) {
		switch t.tag {
		case "":
			if code == 0 {
				out.WriteString(html.UnescapeString(t.raw))
			}
		case "code", "pre":
			if t.closing {
				code = max(0, code-1)
			} else {
				code++
			}
			out.WriteString(codeMark)
		case "br", "p", "div", "li", "td", "th", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "summary":
			out.WriteString("\n")
		}
	}
	return out.String()
}
