// Package tracker is the venue: the one place the CLI reaches GitHub from.
// It defines the backend interface, shaped by the workflow verbs rather
// than by any venue's feature set (SPEC.md §10), the GitHub implementation
// of it — the only one there is, by design — and the pure protocol logic:
// task-ref parsing and state inference. internal/gh, the wrapper over the
// gh binary, has exactly one importer, and it is this package.
package tracker

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// IssueRef identifies an issue by repo and number.
type IssueRef struct {
	Repo   string // owner/repo
	Number int
}

func (r IssueRef) String() string {
	return fmt.Sprintf("%s#%d", r.Repo, r.Number)
}

// Same reports whether two refs name one issue. GitHub takes a repository's
// name in any case and answers with its own.
func (r IssueRef) Same(o IssueRef) bool {
	return r.Number == o.Number && strings.EqualFold(r.Repo, o.Repo)
}

// Milestone is a cc:milestone tracking issue in the hub.
type Milestone struct {
	Ref   IssueRef
	Title string
	Tasks []IssueRef
}

// TitledIssue is an issue's ref and title — all that milestone numbering
// reads from a listing.
type TitledIssue struct {
	Ref   IssueRef
	Title string
}

// Task is a cc:task issue in a spoke.
type Task struct {
	Ref          IssueRef
	Title        string
	Closed       bool
	Assignees    []string
	Labels       []string
	OpenLinkedPR bool
}

// State is an inferred task lifecycle state (SPEC.md §4).
type State string

const (
	Ready      State = "ready"
	InProgress State = "in progress"
	Gated      State = "gated"
	InReview   State = "in review"
	Done       State = "done"
)

// TaskBranchPrefix opens every branch `task start` cuts —
// `task/<n>-<slug>`. The sweep lists under it and reads the task number
// back out of it, so the two live off one constant.
const TaskBranchPrefix = "task/"

// LabelNeedsDecision marks a raised human gate.
const LabelNeedsDecision = "cc:needs-decision"

// LabelMilestone marks a milestone tracking issue in the hub.
const LabelMilestone = "cc:milestone"

// LabelTask marks a task issue in the spoke whose code it changes.
const LabelTask = "cc:task"

// Label is one of the protocol's labels as a repository defines it: the
// name the verbs match on, and the colour and description the protocol
// gives it when it has to create it.
type Label struct {
	Name        string
	Color       string // six hex digits, no leading "#", as the API takes it
	Description string // GitHub's limit is 100 characters
}

// ProtocolLabels is the whole label set (SPEC §4), with the defaults init
// creates a missing one with and checkpoint creates cc:needs-decision
// with. The colours are sampled from the crew images — the mark's cyan for
// the milestone, the test seat's lighter tone of the same hue for the task
// that is part of one, and the review seat's pink for the gate, because a
// gate is a question for a human and review is the seat whose job is
// asking one (the Decision on #283). A label a repository already defines
// is never restyled: the protocol cannot tell a colour the project chose
// from one GitHub generated, so both are left alone.
var ProtocolLabels = []Label{
	{LabelMilestone, "01d4ff", "CodeCrew: the milestone tracking issue in the hub (SPEC §4)"},
	{LabelTask, "92edff", "CodeCrew: a task issue, attached to its milestone as a sub-issue (SPEC §4)"},
	{LabelNeedsDecision, "f0aeff", "CodeCrew: a human gate is raised — the protocol's verbs refuse until it is resolved (SPEC §8)"},
}

// ProtocolLabel returns the default for one label name, matched the way
// GitHub compares label names.
func ProtocolLabel(name string) (Label, bool) {
	for _, l := range ProtocolLabels {
		if strings.EqualFold(l.Name, name) {
			return l, true
		}
	}
	return Label{}, false
}

// FindLabel returns the label in labels that GitHub would call name — the
// comparison is case-insensitive, as it is everywhere else a label name is
// matched.
func FindLabel(labels []Label, name string) (Label, bool) {
	for _, l := range labels {
		if strings.EqualFold(l.Name, name) {
			return l, true
		}
	}
	return Label{}, false
}

// Styled reports whether l already wears want's colour and description.
// Colour is compared case-insensitively: the API answers in lowercase hex
// but accepts either.
func (l Label) Styled(want Label) bool {
	return strings.EqualFold(l.Color, want.Color) && l.Description == want.Description
}

// Comment is one issue or PR comment.
type Comment struct {
	Author  string
	Body    string
	URL     string
	Created time.Time
}

// PR is the review-surface state task finish gates on.
type PR struct {
	// ReviewDecision is GitHub's own verdict on required reviews: empty
	// when no rule applies, "APPROVED" when satisfied, "REVIEW_REQUIRED"
	// when the rule is not met by counted approvals — which come only from
	// write-access principals; a read-only App's review does not count
	// (the superseding Decision on #73).
	ReviewDecision string
	Repo           string
	Number         int
	Author         string
	HeadRef        string // the PR's head branch name
	HeadSHA        string // the head commit as GitHub last saw it — frozen at merge
	BaseRef        string // the branch the PR merges into, whose policy applies
	// MergeStateStatus is GitHub's own reading of whether the PR can merge
	// now — "CLEAN", "BLOCKED", "BEHIND", "UNSTABLE", "UNKNOWN" and the
	// rest. task finish does not gate on it: GitHub decides the merge, and
	// "BLOCKED" may be a ruleset the caller holds a bypass for (#392).
	MergeStateStatus string
	CrossRepo        bool // head lives in another repo (a fork)
	Open             bool
	Merged           bool
	NoChecks         bool // zero CI checks reported — the deterministic gate cannot be satisfied by absence
	// ChecksUnreadable is the permission the installation token lacks to
	// read the checks at all ("checks: read" or "actions: read"), set in
	// place of the raw GraphQL error so the gate can name it (#198).
	ChecksUnreadable string
	ChecksPending    bool // at least one check is still running
	ChecksFailed     bool // at least one check has failed, whatever is still running beside it
	ChecksOK         bool
	// ApprovedBy is who approves the head as it stands: each login whose
	// latest verdict approves, on the commit HeadSHA names. An approval of
	// an earlier commit is in StaleApprovals instead — the commits pushed
	// since were never reviewed, and GitHub withdraws such an approval only
	// where a rule tells it to (M25-R5).
	ApprovedBy     []string
	StaleApprovals []Approval
}

// OpenPR is an open pull request as a listing returns it.
type OpenPR struct {
	Number  int
	BaseRef string
	Body    string
}

// PRText is what a pull request says, in its body and its commits, and
// whether it has merged.
type PRText struct {
	Merged  bool
	Body    string
	Commits []string // each commit's whole message
	// Truncated says Commits is not known to be all of them: GitHub lists
	// no more than 250 of a pull request's commits, on however many pages.
	Truncated bool
}

// Approval is one login's approving review and the commit it was made on.
type Approval struct {
	Login  string
	Commit string
}

// NotFound classifies GitHub's answer that what was asked for is not there,
// or not there for this token.
func NotFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "HTTP 404")
}

// NoChecksReported classifies gh's "no checks reported" failure mode:
// `gh pr checks` on a checkless PR prints nothing parseable and exits
// nonzero, so it surfaces as an error rather than an empty list.
func NoChecksReported(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no checks reported")
}

// MissingChecksPermission classifies the failure an installation token
// meets on a private repo when its App lacks a permission `gh pr checks`
// reads with: GitHub answers "Resource not accessible by integration" and
// names the GraphQL path it refused. Under statusCheckRollup that is
// checks: read — or actions: read when the path reaches
// checkSuite.workflowRun, the field gh reads for the workflow column
// (#198). It returns the missing permission, or "" for every other error:
// the same message on an unrelated path is not this failure.
func MissingChecksPermission(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if !strings.Contains(msg, "Resource not accessible by integration") {
		return ""
	}
	i := strings.Index(msg, "statusCheckRollup")
	if i < 0 {
		return ""
	}
	if strings.Contains(msg[i:], "checkSuite.workflowRun") {
		return "actions: read"
	}
	return "checks: read"
}

// Tracker is the venue seam: every invocation of gh and every GitHub REST
// or GraphQL call the CLI makes goes through this one interface, in this
// one package, shaped by the workflow verbs rather than by any venue's
// feature set. GitHub is the only implementation and is meant to be — a
// second venue is backlog until a community asks for one (#194) — so
// nothing anywhere names another. The venue's own knowledge that is not a
// call at all (its URL grammar, its error classifiers) sits beside the
// interface as package functions in venue.go, where a fake has no business
// scripting it.
type Tracker interface {
	// OpenMilestones returns the open cc:milestone issues in the hub repo.
	OpenMilestones(hub string) ([]Milestone, error)
	// MilestoneIssues returns every cc:milestone issue in the hub, open or
	// closed, with its title — the listing milestone-number derivation and
	// the post-create collision check read. The listing is label-filtered
	// and eventually consistent: it can lag an issue created seconds ago
	// (#195).
	MilestoneIssues(hub string) ([]TitledIssue, error)
	// RecentIssues returns the newest issues in repo, newest first, with no
	// label filter and pull requests excluded — the first page only. It
	// catches a milestone the label-filtered listing has not indexed yet.
	RecentIssues(repo string) ([]TitledIssue, error)
	// Task fetches one task issue.
	Task(ref IssueRef) (Task, error)
	// IssueBody fetches an issue's body text.
	IssueBody(ref IssueRef) (string, error)
	// IssueLabels fetches the labels on an issue or a pull request — the
	// REST issues endpoint serves both, where Task's GraphQL issue query
	// answers NOT_FOUND for a PR; a gate may be recorded on the scaffold
	// PR (.codecrew/roles/coordinator.md), so checkpoint reads labels this way.
	IssueLabels(ref IssueRef) ([]string, error)
	// CreateIssue opens an issue and returns its ref.
	CreateIssue(repo, title, body string, labels []string) (IssueRef, error)
	// EditIssue replaces an issue's title and body.
	EditIssue(ref IssueRef, title, body string) error
	// AddSubIssue attaches child to parent as a GitHub sub-issue; the parent
	// tracks progress natively, so nothing is hand-maintained.
	AddSubIssue(parent, child IssueRef) error
	// SubIssues lists the refs attached to parent as sub-issues.
	SubIssues(parent IssueRef) ([]IssueRef, error)
	// Comment posts an issue (or PR) comment.
	Comment(ref IssueRef, body string) error
	// AddLabel applies a label.
	AddLabel(ref IssueRef, label string) error
	// Labels returns the labels repo defines — what exists to be applied,
	// with the colour and description each carries, not what any issue
	// carries.
	Labels(repo string) ([]Label, error)
	// CreateLabel defines a label in repo with its colour and description.
	CreateLabel(repo string, label Label) error
	// UpdateLabel restyles an existing label: its colour and description
	// become the ones given, and its name is left as the repo spells it.
	UpdateLabel(repo string, label Label) error
	// Assign assigns a login to an issue.
	Assign(ref IssueRef, login string) error
	// Viewer returns the login the current credentials act as.
	Viewer() (string, error)
	// DevelopBranch creates a branch linked to the issue.
	DevelopBranch(ref IssueRef, name string) error
	// ClosingPRs returns numbers of PRs that will close (or closed) the
	// issue, in the issue's own repo.
	ClosingPRs(ref IssueRef, includeClosed bool) ([]int, error)
	// OpenPRs lists a repo's open pull requests with their bodies and bases.
	// It is how a PR ClosingPRs cannot see is found: GitHub ignores the
	// closing keyword of a PR into any branch but the default one.
	OpenPRs(repo string) ([]OpenPR, error)
	// PRInfo fetches the gate-relevant state of one PR.
	PRInfo(repo string, number int) (PR, error)
	// ClosingReferences lists the issues GitHub itself will close when this
	// pull request merges — the closing keywords its own parser found in
	// the PR body, which is a different reader from the protocol's and sees
	// prose the protocol never treats as a reference (#303). Titled,
	// because a note about an issue nobody meant to close has to name it.
	ClosingReferences(repo string, number int) ([]TitledIssue, error)
	// PRText returns what a pull request says: its body, and the full
	// message of each of its commits, which a rebase merge puts on the base
	// branch as they are.
	PRText(repo string, number int) (PRText, error)
	// MergePR asks GitHub to rebase-merge a PR whose head is still sha —
	// the head task finish gated. GitHub evaluates the request, a ruleset
	// bypass the caller holds included, and a refusal comes back as its
	// own error (#392).
	MergePR(repo string, number int, sha string) error
	// MergePRBypass is the merge task finish --bypass makes. It is the same
	// request as MergePR — GitHub decides bypass eligibility, and fails
	// with its own error when the caller is not a bypass actor — kept as
	// its own call so the recorded bypass is its own path in the verb.
	MergePRBypass(repo string, number int, sha string) error
	// ReportedChecks lists the names of the check runs and the contexts
	// of the commit statuses that have reported on a commit — what a
	// branch policy's required status check is matched against.
	ReportedChecks(repo, sha string) ([]string, error)
	// RecentPRHeads returns the head commits of the newest pull requests
	// into base, open or closed, newest first, at most limit of them.
	RecentPRHeads(repo, base string, limit int) ([]string, error)
	// MergeCommit returns the commit a merged PR left on the base branch,
	// or "" when it has none yet. A rebase merge rewrites the head, so the
	// head SHA is not that commit — task finish names this one when it
	// closes the captures the task adopted.
	MergeCommit(repo string, number int) (string, error)
	// CloseIssue closes an issue with a closing comment.
	CloseIssue(ref IssueRef, comment string) error
	// Comments lists issue (or PR) comments.
	Comments(ref IssueRef) ([]Comment, error)
	// Discussion lists everything written on a pull request that can ask
	// for something, wherever GitHub keeps it: the conversation's comments,
	// the submitted reviews, and the inline comments with the replies in
	// their threads. A review that approves, or was dismissed, and says
	// nothing is left out. A comment-only review or a changes request is in
	// it without text too.
	Discussion(pr IssueRef) ([]Comment, error)
	// HasMilestoneDoc reports whether docs/milestones/<n>-*.md exists on the
	// default branch of repo.
	HasMilestoneDoc(repo string, n int) (bool, error)
	// FileContent fetches a file from the default branch of repo.
	FileContent(repo, path string) ([]byte, error)
	// Workflows lists the repository's Actions workflows — each one's
	// path and state — the read that says whether anything will report a
	// check on a pull request before one exists (#391). A repository with
	// none answers an empty listing, not an error.
	Workflows(repo string) ([]Workflow, error)
	// LinkedBranches lists the branch names linked to an issue — the
	// relation task start creates through gh issue develop.
	LinkedBranches(ref IssueRef) ([]string, error)
	// TaskBranches lists repo's `task/<n>-<slug>` branch names, filtered at
	// the server by ref prefix: one listing per repo, and no branch outside
	// the protocol's own naming can enter a sweep's candidate set. truncated
	// reports that the repo carries more of them than one page holds, so a
	// caller can say so rather than sweep a silent subset.
	TaskBranches(repo string) (names []string, truncated bool, err error)
	// OpenPRsForBranch lists the numbers of open pull requests whose head is
	// branch. It is the relation ClosingPRs cannot see: a PR need not carry
	// a `Closes` line for the issue whose branch it works on, and deleting
	// a branch closes every PR open on it.
	OpenPRsForBranch(repo, branch string) ([]int, error)
	// BranchAhead reports how many commits branch carries beyond repo's
	// default branch and the branch's current tip; an error when the branch
	// does not exist.
	BranchAhead(repo, branch string) (ahead int, sha string, err error)
	// DeleteBranch deletes a branch ref.
	DeleteBranch(repo, branch string) error
	// RepoInfo fetches the repo settings the verbs consult.
	RepoInfo(repo string) (RepoInfo, error)

	// The venue beyond issues and pull requests: the client's own version,
	// the repository a directory belongs to, an account, a team, and the
	// App endpoints a GitHub App is created and configured through. Their
	// implementations and their doc comments are in venue.go.

	// ClientVersion returns the installed venue client's release, which
	// the verbs hold a floor on.
	ClientVersion() (string, error)
	// CurrentRepo returns the owner/repo of the repository in the working
	// directory.
	CurrentRepo() (string, error)
	// RepoInDir is CurrentRepo for a named directory, with the default
	// branch alongside — the read init makes against the tree it is
	// scaffolding rather than the process's own directory.
	RepoInDir(dir string) (repo, defaultBranch string, err error)
	// BranchRuleTypes lists the types of the rules that apply to a branch.
	BranchRuleTypes(repo, branch string) ([]string, error)
	// BranchRules lists the rules in force on a branch, each with the
	// status checks it requires.
	BranchRules(repo, branch string) ([]BranchRule, error)
	// TeamMembers returns a team's member logins.
	TeamMembers(org, team string) ([]string, error)
	// AccountType reports what the venue holds at a login — "User",
	// "Bot", "Organization" — or its own not-found error.
	AccountType(login string) (string, error)
	// APIReachable resolves one API path with the caller's credentials.
	APIReachable(path string) error
	// AppManifestConversion exchanges an App-manifest code for the created
	// App's credentials.
	AppManifestConversion(code string) (*AppCredentials, error)
	// AppRequest performs one REST call signed as the App itself — the one
	// transport that cannot be the venue's CLI, since an App JWT is
	// neither a user nor an installation credential. Status and body come
	// back unread; the caller names its own conditions from them.
	AppRequest(client *http.Client, jwt, method, path string, body any) (status int, data []byte, err error)
}

// BranchRule is one rule in force on a branch, as the rules endpoint
// reports it: its type, and for a "required_status_checks" rule the
// contexts it requires — the name a check run or commit status must report
// under for the merge to proceed.
type BranchRule struct {
	Type   string
	Checks []string
}

// Workflow is one Actions workflow as the listing reports it: its path —
// `.github/workflows/<file>` for one the repository holds, `dynamic/...`
// for one GitHub manages — and its state, `active` when it runs.
type Workflow struct {
	Path  string
	State string
}

// RepoInfo is the slice of repository settings the verbs read.
type RepoInfo struct {
	DefaultBranch       string
	DeleteBranchOnMerge bool
	// Private is whether the venue serves the repository's pages only to
	// those it admits — an anonymous fetch of any of them answers 404.
	Private bool
}

// InferState derives a task's lifecycle state from tracker signals, most
// terminal first: Done > Gated > In review > In progress > Ready.
func InferState(t Task) State {
	switch {
	case t.Closed:
		return Done
	case hasLabel(t, LabelNeedsDecision):
		return Gated
	case t.OpenLinkedPR:
		return InReview
	case len(t.Assignees) > 0:
		return InProgress
	default:
		return Ready
	}
}

func hasLabel(t Task, name string) bool { return ContainsLabel(t.Labels, name) }

// HasLabel reports whether the task carries the label.
func HasLabel(t Task, name string) bool { return hasLabel(t, name) }

// ContainsLabel reports whether name is among labels, case-insensitively,
// as GitHub compares label names.
func ContainsLabel(labels []string, name string) bool {
	for _, l := range labels {
		if strings.EqualFold(l, name) {
			return true
		}
	}
	return false
}

var refPattern = regexp.MustCompile(`^(?:([\w.-]+/[\w.-]+))?#?(\d+)$`)

// ParseRef parses "12", "#12", or "owner/repo#12"; bare and short forms
// resolve against defaultRepo.
func ParseRef(s, defaultRepo string) (IssueRef, error) {
	m := refPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return IssueRef{}, fmt.Errorf("bad issue ref %q (want N, #N, or owner/repo#N)", s)
	}
	repo := m[1]
	if repo == "" {
		repo = defaultRepo
	}
	n, _ := strconv.Atoi(m[2])
	return IssueRef{Repo: repo, Number: n}, nil
}

var milestoneTitle = regexp.MustCompile(`^M(\d+)\s*:`)

// MilestoneNumber extracts n from a milestone title of the form "M<n>: ...".
func MilestoneNumber(title string) (int, bool) {
	m := milestoneTitle.FindStringSubmatch(strings.TrimSpace(title))
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

// NextMilestoneNumber derives the next milestone number from existing
// milestone issue titles.
func NextMilestoneNumber(titles []string) int {
	max := 0
	for _, t := range titles {
		if n, ok := MilestoneNumber(t); ok && n > max {
			max = n
		}
	}
	return max + 1
}

// MilestoneNumberHolder returns the first issue in the listings, other than
// self, whose title carries "M<n>:" — the collision `milestone new` checks
// for after creating — or nil when the number is self's alone.
func MilestoneNumberHolder(n int, self IssueRef, listings ...[]TitledIssue) *TitledIssue {
	for _, issues := range listings {
		for i := range issues {
			if issues[i].Ref == self {
				continue
			}
			if got, ok := MilestoneNumber(issues[i].Title); ok && got == n {
				return &issues[i]
			}
		}
	}
	return nil
}

// Titles flattens listings into the titles NextMilestoneNumber reads.
func Titles(listings ...[]TitledIssue) []string {
	var titles []string
	for _, issues := range listings {
		for _, is := range issues {
			titles = append(titles, is.Title)
		}
	}
	return titles
}

// PlanPlaceholder is the Plan section content task new writes; task start
// refuses while it is still in place.
const PlanPlaceholder = "_To be written by the implementer before the first commit._"

// PlanPresent reports whether the task body's Plan section has real content.
func PlanPresent(body string) bool {
	content := section(NormalizeLineEndings(body), "## Plan")
	content = strings.ReplaceAll(content, PlanPlaceholder, "")
	return strings.TrimSpace(content) != ""
}

// AdoptsHeading opens the task-body section listing the backlog issues a
// task adopts (SPEC §4). `task new --adopts` writes it; `task finish`
// reads it and closes each capture once the merge is done.
const AdoptsHeading = "## Adopts"

// Adoption is one backlog issue a task adopts: the capture's ref, and its
// title as it read at the moment of adoption.
type Adoption struct {
	Ref   IssueRef
	Title string
}

// AdoptsBlock renders the ## Adopts section for a task body in taskRepo —
// a leading blank line, the heading, one list line per capture — or the
// empty string when a task adopts nothing, so a body without adoptions is
// byte for byte the body task new has always written. A ref in the task's
// own repo is written short (`#193`), one elsewhere in full; the title
// follows it for the reader.
func AdoptsBlock(taskRepo string, adopted []Adoption) string {
	if len(adopted) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + AdoptsHeading + "\n")
	for _, a := range adopted {
		b.WriteString("- " + ShortRef(a.Ref, taskRepo))
		if t := strings.TrimSpace(a.Title); t != "" {
			b.WriteString(" — " + t)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// ShortRef writes a ref the way a body in repo reads it: `#N` in the same
// repo, `owner/repo#N` anywhere else.
func ShortRef(ref IssueRef, repo string) string {
	if ref.Repo == repo {
		return fmt.Sprintf("#%d", ref.Number)
	}
	return ref.String()
}

// adoptedLine matches one entry of the ## Adopts section: a list marker,
// then the ref. Only the ref at the head of the line is one — the prose
// after it is the capture's title, so a title carrying a `#42` of its own
// is not a second adoption, and nothing task finish closes was ever
// merely quoted.
var adoptedLine = regexp.MustCompile(`(?m)^[ \t]*[-*][ \t]+((?:[\w.-]+/[\w.-]+)?#\d+)\b`)

// AdoptedRefs returns the captures listed under a task body's ## Adopts
// section, in the order written, deduplicated; a bare `#N` resolves
// against defaultRepo, the task's own repo. No section, or none of its
// lines carrying a ref, is no adoptions.
//
// The body is read through StripCode first, as the verdict scan and the
// citation walk read a comment (M13-R6): a ref quoted in a fenced block,
// an indented block or an inline span is content, not an adoption. That
// rule matters more here than anywhere it already held — what this returns
// is what task finish closes after a merge, where nothing can refuse — so
// the section is found by heading rather than by substring too
// (adoptsSection).
func AdoptedRefs(body, defaultRepo string) []IssueRef {
	var refs []IssueRef
	seen := map[IssueRef]bool{}
	for _, m := range adoptedLine.FindAllStringSubmatch(adoptsSection(StripCode(NormalizeLineEndings(body))), -1) {
		ref, err := ParseRef(m[1], defaultRepo)
		if err != nil || seen[ref] {
			continue
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	return refs
}

// adoptsHeadingLine matches the ## Adopts heading as a heading — at the
// head of a line, up to three columns of indentation as CommonMark allows,
// the text exact, trailing spaces ignored — and sectionEnd matches the
// heading of level 1 or 2 that ends it.
var (
	adoptsHeadingLine = regexp.MustCompile(`(?m)^ {0,3}` + AdoptsHeading + `[ \t]*$`)
	sectionEnd        = regexp.MustCompile(`(?m)^ {0,3}#{1,2} `)
)

// adoptsSection returns the text under the ## Adopts heading. section()
// finds its heading by substring, which is enough where a miss costs a
// presence check (PlanPresent) or an ID list (RequirementIDs); here it is
// not, because prose that merely quotes the heading would shadow the real
// section and decide what task finish closes — and a task about this
// feature quotes it (#270's own Goal does). So the heading is matched as a
// heading and the section runs to the next one of level 1 or 2.
func adoptsSection(body string) string {
	loc := adoptsHeadingLine.FindStringIndex(body)
	if loc == nil {
		return ""
	}
	rest := body[loc[1]:]
	if end := sectionEnd.FindStringIndex(rest); end != nil {
		rest = rest[:end[0]]
	}
	return rest
}

// AdoptionRecord is the comment task new posts on a capture, so the
// backlog issue itself says which task now carries it.
func AdoptionRecord(task IssueRef) string {
	return fmt.Sprintf("**Adopted by** %s — this issue is delivered as that task, and `gh codecrew task finish` closes it when the task's pull request merges (SPEC §4). The PR needs no `Closes` line for it.", task)
}

// AdoptionClose is the comment task finish closes a capture with: the task
// that adopted it, the pull request that delivered it, and the commit the
// merge left on the default branch when that could be read.
func AdoptionClose(task, pr IssueRef, sha string) string {
	msg := fmt.Sprintf("Closed by `gh codecrew task finish %d`: adopted by %s and delivered by %s", task.Number, task, pr)
	if sha != "" {
		msg += fmt.Sprintf(", merged as %s", sha)
	}
	return msg + "."
}

// section returns the text between the given heading and the next "## ".
func section(body, heading string) string {
	_, rest, found := strings.Cut(body, heading)
	if !found {
		return ""
	}
	if i := strings.Index(rest, "\n## "); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// Record is one Decision or Deviation captured in a comment.
type Record struct {
	Kind   string // "Decision" or "Deviation"
	Label  string // the label as written, e.g. "**Decision (superseding …):**"
	Source string // the issue/PR ref the comment was found on
	Author string
	Body   string
	URL    string
}

// recordLabel matches a record label at the start of a paragraph: the bare
// SPEC §4 form (**Decision:**) or a qualified one (**Decision (…):**) — the
// qualifier is kept verbatim in Record.Label and carries no semantics. A
// gate resolution (**Gate resolved:**, SPEC §8) is a decision made at a
// human gate, so it is captured as a Decision record.
var recordLabel = regexp.MustCompile(`^\*\*(Decision|Deviation|Gate resolved)(\s*\([^\n]*?\))?:\*\*`)

// gateRaisedLabel matches a raised gate at the start of a paragraph, and
// gateResolvedLabel its resolution — the same placement rule the record
// labels obey, and the same optional parenthetical qualifier (SPEC §4).
// **Gate raised:** is not a record: it states a question, and only its
// **Gate resolved:** answer is gathered as a Decision.
var (
	gateRaisedLabel   = regexp.MustCompile(`^\*\*Gate raised(\s*\([^\n]*?\))?:\*\*`)
	gateResolvedLabel = regexp.MustCompile(`^\*\*Gate resolved(\s*\([^\n]*?\))?:\*\*`)
)

// continuationLabel opens a paragraph that belongs to the record before it.
var continuationLabel = regexp.MustCompile(`^\*\*(Why|Trade-off|Rejected):\*\*`)

// otherLabel is any other bold label opening a paragraph — it ends the
// record before it without starting one.
var otherLabel = regexp.MustCompile(`^\*\*[^*\n]+:\*\*`)

var paragraphBreak = regexp.MustCompile(`\n[ \t]*\n`)

// ExtractRecords finds Decision/Deviation records in comments per the SPEC
// §4 convention, one record per labelled paragraph: a paragraph opening
// with a record label starts a record; the unlabelled and **Why:** /
// **Trade-off:** / **Rejected:** paragraphs after it belong to it until the
// next label. A comment that is one record is one record; a record written
// after other text in the same comment (a review round-up that ends with a
// Deviation) is still gathered. A label mentioned mid-line is not a record.
func ExtractRecords(source IssueRef, comments []Comment) []Record {
	var records []Record
	for _, c := range comments {
		var open *Record
		for _, para := range paragraphs(NormalizeLineEndings(c.Body)) {
			if m := recordLabel.FindStringSubmatch(para); m != nil {
				kind := m[1]
				if kind == "Gate resolved" {
					kind = "Decision"
				}
				records = append(records, Record{Kind: kind, Label: m[0], Source: source.String(), Author: c.Author, Body: para, URL: c.URL})
				open = &records[len(records)-1]
				continue
			}
			if open == nil {
				continue
			}
			if otherLabel.MatchString(para) && !continuationLabel.MatchString(para) {
				open = nil
				continue
			}
			open.Body += "\n\n" + para
		}
	}
	return records
}

// requirementID matches a bold requirement ID as written in milestone
// bodies (**M3-R1**); verdictLine matches the QA verdict convention with
// the state inside the bold (**M3-R1 — satisfied.**), so requirement
// definition lines never parse as verdicts.
var (
	requirementID = regexp.MustCompile(`\*\*(M\d+-R\d+)\*\*`)
	verdictLine   = regexp.MustCompile(`(?i)\*\*(M\d+-R\d+)\s*[—–-]+\s*(satisfied|not satisfied|untestable)\b`)
)

// RequirementIDs extracts the ordered, deduplicated requirement IDs from a
// milestone body's Requirements section.
func RequirementIDs(body string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, m := range requirementID.FindAllStringSubmatch(section(NormalizeLineEndings(body), "## Requirements"), -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			ids = append(ids, m[1])
		}
	}
	return ids
}

// MismatchedRequirementIDs returns the IDs under a milestone body's
// Requirements section whose milestone number is not n, in the order they
// appear — SPEC §4's grammar made enforceable: a requirement ID is
// M<milestone>-R<k>, and M13's requirements are M13-R1, M13-R2, … The
// callers refuse REQUIREMENT_ID_MISMATCH on a non-empty result (status
// prints it instead: it reports rather than gates). An ID whose number
// matches by a prefix only — M1-R1 under M13 — is a mismatch: the number
// is compared as a number, not as text.
func MismatchedRequirementIDs(body string, n int) []string {
	var bad []string
	for _, id := range RequirementIDs(body) {
		num, _, _ := strings.Cut(strings.TrimPrefix(id, "M"), "-")
		if got, err := strconv.Atoi(num); err != nil || got != n {
			bad = append(bad, id)
		}
	}
	return bad
}

// Verdict is one QA requirement verdict found in a comment
// (.codecrew/roles/qa.md).
type Verdict struct {
	ID     string
	State  string // "satisfied", "not satisfied", or "untestable"
	Author string
}

// ParseVerdicts scans comments in order for verdict lines, at most one per
// requirement ID per comment — the first match in the comment — with all
// three Markdown code forms stripped first (StripCode: spans, fenced blocks
// and blocks indented four columns anywhere they do not continue a
// paragraph), so a verdict quoted back inside code is content, not a
// verdict, exactly as a URL in code is not a citation.
//
// Supersession is therefore per comment: callers filter by author role and
// take the last entry per ID, which now means "the latest comment carrying
// a verdict for that ID wins, and within it the first match counts"
// (SPEC §6, M13-R6). Until protocol 2.0 the last match anywhere won, so a
// QA comment that restated an earlier verdict below its own superseded it.
func ParseVerdicts(comments []Comment) []Verdict {
	var verdicts []Verdict
	for _, c := range comments {
		seen := map[string]bool{}
		for _, m := range verdictLine.FindAllStringSubmatch(StripCode(NormalizeLineEndings(c.Body)), -1) {
			if seen[m[1]] {
				continue
			}
			seen[m[1]] = true
			verdicts = append(verdicts, Verdict{
				ID:     m[1],
				State:  strings.ToLower(m[2]),
				Author: c.Author,
			})
		}
	}
	return verdicts
}

// Strike words: the two lines the coordination layer posts on a milestone
// issue to change a requirement's scope (SPEC §4, M18-R4). They are not QA
// verdicts — verdictLine keeps its three words, so a QA comment that writes
// "struck" is neither — and they are read by the verdicts' own reading.
const (
	Struck     = "struck"
	Reinstated = "reinstated"
)

// strikeLine matches `**M8-R2 — struck.** <decision link>` and its
// `reinstated` twin: the ID and the word inside the bold, as a verdict has
// them, then the rest of the line, which carries the decision link.
var strikeLine = regexp.MustCompile(`(?i)\*\*(M\d+-R\d+)\s*[—–-]+\s*(struck|reinstated)\b[^*\n]*\*\*([^\n]*)`)

// commentURL matches a GitHub issue-comment URL — the only form a strike's
// decision link takes: the record it names is one comment, on one issue.
var commentURL = regexp.MustCompile(`https://github\.com/([\w.-]+/[\w.-]+)/issues/(\d+)#issuecomment-(\d+)`)

// CommentURLForm is the shape of a decision link, for the refusal that
// names it.
const CommentURLForm = "https://github.com/<owner>/<repo>/issues/<n>#issuecomment-<id>"

// Strike is one struck or reinstated line found in a comment.
type Strike struct {
	ID       string
	Word     string // Struck or Reinstated
	Decision string // the first issue-comment URL after the bold, or ""
	Author   string
	URL      string // the comment the line was posted in
}

// ParseStrikes scans comments in order for struck and reinstated lines,
// exactly as ParseVerdicts scans for verdicts: code stripped first, at most
// one line per requirement ID per comment — the first — so a comment may
// quote the line it supersedes inside code without superseding itself.
// Callers filter by author and take the last entry per ID.
func ParseStrikes(comments []Comment) []Strike {
	var strikes []Strike
	for _, c := range comments {
		seen := map[string]bool{}
		for _, m := range strikeLine.FindAllStringSubmatch(StripCode(NormalizeLineEndings(c.Body)), -1) {
			if seen[m[1]] {
				continue
			}
			seen[m[1]] = true
			strikes = append(strikes, Strike{
				ID:       m[1],
				Word:     strings.ToLower(m[2]),
				Decision: commentURL.FindString(m[3]),
				Author:   c.Author,
				URL:      c.URL,
			})
		}
	}
	return strikes
}

// StrikeLine is the line `milestone strike` posts: the ID and the word in
// bold, then the decision link.
func StrikeLine(id, word, decision string) string {
	return fmt.Sprintf("**%s — %s.** %s", id, word, decision)
}

// ParseCommentURL reads an issue-comment URL into the issue it is on and
// the comment's id. Anything else — a bare issue link, a PR comment, a
// review — is not a comment URL, and ok is false.
func ParseCommentURL(u string) (ref IssueRef, id string, ok bool) {
	m := commentURL.FindStringSubmatch(strings.TrimSpace(u))
	if m == nil || m[0] != strings.TrimSpace(u) {
		return IssueRef{}, "", false
	}
	n, _ := strconv.Atoi(m[2])
	return IssueRef{Repo: m[1], Number: n}, m[3], true
}

// CommentID is the id an issue comment's URL ends in, or "".
func CommentID(u string) string {
	if m := commentURL.FindStringSubmatch(u); m != nil {
		return m[3]
	}
	return ""
}

// NamesRequirement reports whether text names the requirement ID as a
// whole word — M8-R2 is named by "strike M8-R2." and not by "M8-R21".
func NamesRequirement(text, id string) bool {
	return regexp.MustCompile(`(^|[^\w-])` + regexp.QuoteMeta(id) + `($|[^\w-])`).MatchString(text)
}

// struckThroughID matches a still-bold requirement ID opening a
// strikethrough: `~~**M8-R2**~~`, or `~~**M8-R2** — text~~`.
var struckThroughID = regexp.MustCompile(`~~[ \t]*\*\*(M\d+-R\d+)\*\*`)

// StruckThroughIDs returns the requirement IDs under a milestone body's
// Requirements section that are still bold but struck through in the body.
// They are requirements like any other — RequirementIDs counts them, and a
// strikethrough in the body means nothing to the protocol, because a body
// edit is not a record (SPEC §4) — so the only use of this list is to say
// so: status notes each one that carries no strike.
func StruckThroughIDs(body string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, m := range struckThroughID.FindAllStringSubmatch(section(NormalizeLineEndings(body), "## Requirements"), -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			ids = append(ids, m[1])
		}
	}
	return ids
}

// paragraphs splits a comment body the way ExtractRecords reads it: on a
// blank line, each paragraph trimmed and the empty ones dropped. The body
// arrives with LF line endings — its two callers are exported scanners,
// and both normalise at their entry (NormalizeLineEndings) — so the split
// does not do it again. The precondition is not prose alone: both callers
// are read with a CRLF fixture handed straight to them, no reader in the
// path, so a third caller that skipped the normalisation would fail those
// rows rather than quietly reopening #296.
func paragraphs(body string) []string {
	var out []string
	for _, para := range paragraphBreak.Split(strings.TrimSpace(body), -1) {
		if para = strings.TrimSpace(para); para != "" {
			out = append(out, para)
		}
	}
	return out
}

// UnresolvedGates returns, in the order they were raised, the comments
// carrying a **Gate raised:** paragraph that no later **Gate resolved:**
// answers — one entry per gate, so a comment raising two gates that are
// never answered appears twice.
//
// Two rules, both tightened in protocol 2.0 (M13-R6):
//
//   - Placement. A gate is recognised per paragraph, anywhere in a
//     comment, exactly as the record labels are (SPEC §4). Until 2.0 only
//     a comment whose body opened with the label counted, so a gate raised
//     as a comment's second paragraph did not exist to task finish.
//   - Resolution. Only a **Gate resolved:** paragraph resolves, and it
//     resolves every gate still open before it — a human may answer
//     several questions in one comment — never the gates raised after it.
//     A bare **Decision:** resolves nothing, which is SPEC §8's wording;
//     until 2.0 any Decision anywhere later cleared every gate at once.
//
// The cc:needs-decision label remains the hard block; this is the record
// behind it.
func UnresolvedGates(comments []Comment) []Comment {
	var open []Comment
	for _, c := range comments {
		for _, para := range paragraphs(NormalizeLineEndings(c.Body)) {
			switch {
			case gateRaisedLabel.MatchString(para):
				open = append(open, c)
			case gateResolvedLabel.MatchString(para):
				open = nil
			}
		}
	}
	return open
}

// issueRefText matches a reference to an issue as GitHub reads one in prose:
// #12, GH-12, owner/repo#12, or the issue's or pull request's URL. Its groups are the repo of the
// short form, the repo of the URL, and the number.
const issueRefText = `(?:([\w.-]+/[\w.-]+)?#|GH-|https?://(?:www\.)?github\.com/([\w.-]+/[\w.-]+)/(?:issues|pull)/)(\d+)\b`

var (
	htmlComment  = regexp.MustCompile(`(?s)<!--.*?(?:-->|\z)`)
	partOfLine   = regexp.MustCompile(`(?im)^[ \t*_-]*part of:?[ \t]+` + issueRefText)
	closingWords = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?\s+` + issueRefText)
)

// refsAfter lists the issues text names after pattern, a bare number being
// one in repo.
func refsAfter(pattern *regexp.Regexp, text, repo string) []IssueRef {
	var refs []IssueRef
	for _, m := range pattern.FindAllStringSubmatch(text, -1) {
		ref := IssueRef{Repo: m[1] + m[2]}
		if ref.Repo == "" {
			ref.Repo = repo
		}
		var err error
		if ref.Number, err = strconv.Atoi(m[3]); err == nil {
			refs = append(refs, ref)
		}
	}
	return refs
}

func namesRef(pattern *regexp.Regexp, text string, ref IssueRef) bool {
	return slices.ContainsFunc(refsAfter(pattern, text, ref.Repo), ref.Same)
}

// SaysItCloses reports whether a pull request body in the task's own repo
// asks for the task to be closed. It is what the author wrote, not what
// GitHub will do: ClosingReferences answers that.
func SaysItCloses(body string, task IssueRef) bool {
	return namesRef(closingWords, stripCode(NormalizeLineEndings(body), codeMark), task)
}

// PartOf reports whether the pull request, in the task's own repo, says it
// is part of task: a line of its body opening `Part of #<n>`. A mention of
// the task anywhere else is prose — `Unlike #12` belongs to nothing — and so
// is a ref inside code, by the rule every other reader here keeps, or in an
// HTML comment, which nobody reading the pull request sees.
func (t PRText) PartOf(task IssueRef) bool {
	body := stripCode(NormalizeLineEndings(t.Body), codeMark)
	return namesRef(partOfLine, htmlComment.ReplaceAllString(body, codeMark), task)
}

// Closes lists the issues the text of a pull request in repo would close on
// merge: a closing keyword before a ref in the body, or in a commit message,
// where GitHub acts on it once the commit is on the default branch and its
// list of the pull request's closing references does not show it.
func (t PRText) Closes(repo string) []IssueRef {
	refs := refsAfter(closingWords, stripCode(NormalizeLineEndings(t.Body), codeMark), repo)
	for _, message := range t.Commits {
		refs = append(refs, refsAfter(closingWords, message, repo)...)
	}
	return refs
}

// PieceRecord is the comment task finish --piece leaves on the task: which
// part of it merged, as which commit, and who merged it. sha is empty when
// GitHub has not reported the merge commit.
func PieceRecord(pr IssueRef, sha, login string) string {
	commit := ""
	if sha != "" {
		commit = " as " + sha
	}
	return fmt.Sprintf("**Partial PR merged:** %s%s, by @%s with `gh codecrew task finish --piece` (SPEC §4). The task stays open until the pull request that closes it merges.", pr, commit, login)
}

var pieceRecord = regexp.MustCompile(`(?m)^\*\*Partial PR merged:\*\* ([\w.-]+/[\w.-]+)#(\d+)\b`)

// MergedPieces lists the partial pull requests a task's comments record as
// merged, in the task's own repo, each once and in the order recorded.
// Nothing on GitHub links them to the task: they close nothing.
func MergedPieces(comments []Comment, task IssueRef) []int {
	var prs []int
	for _, c := range comments {
		for _, m := range pieceRecord.FindAllStringSubmatch(StripCode(c.Body), -1) {
			n, err := strconv.Atoi(m[2])
			if err == nil && strings.EqualFold(m[1], task.Repo) && !slices.Contains(prs, n) {
				prs = append(prs, n)
			}
		}
	}
	return prs
}

// StartRecord is the exact comment task start posts for every start; a
// record is only what the named login posted itself.
func StartRecord(login string) string { return "**Started by** @" + login + "." }

// StartedBy returns the login that started a task, from the one record
// task start leaves: the latest `**Started by** @<login>.` comment —
// accepted only when its body is exactly that record and its author is
// the login it names (a comment that merely begins with the phrase, or
// names someone else, is prose, not a record: checky's finding on PR
// #176). Every start posts one, so the latest is the current owner across
// restarts and handovers.
//
// Empty means nothing records a start, and under 2.0 that is a fact about
// the task rather than a gap to be filled: the first assignee was the 1.0
// fallback "for tasks started before the record existed", which gave every
// assigned-but-never-started task an implicit owner, and it is deleted
// with the rest of the shims (M13-R7). A task with no start record has no
// owner, and task finish refuses it — the fix is to run task start (SPEC
// §6, §8).
func StartedBy(comments []Comment) string {
	for i := len(comments) - 1; i >= 0; i-- {
		body := strings.TrimSpace(NormalizeLineEndings(comments[i].Body))
		rest, ok := strings.CutPrefix(body, "**Started by** @")
		if !ok || !strings.HasSuffix(rest, ".") {
			continue
		}
		login := strings.TrimSuffix(rest, ".")
		if login == "" || strings.ContainsAny(login, " \n\t") || !SameLogin(comments[i].Author, login) {
			continue
		}
		return login
	}
	return ""
}

// SameLogin compares two GitHub logins the way the routing table does:
// the "[bot]" suffix an App token's viewer carries is not part of the
// identity, and logins are case-insensitive.
func SameLogin(a, b string) bool {
	norm := func(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(s, "@"), "[bot]")) }
	return norm(a) == norm(b)
}
