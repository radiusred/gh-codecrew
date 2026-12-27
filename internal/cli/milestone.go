package cli

import (
	"flag"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/radiusred/gh-codecrew/internal/config"
	"github.com/radiusred/gh-codecrew/internal/tracker"
)

// Tasks have no body section: they are attached as GitHub sub-issues, which
// the milestone issue tracks natively.
const milestoneTemplate = `## Goal
%s

## Requirements
%s

## Gates
_What "done" means beyond CI: e2e suites, manual UAT, sign-offs._
`

// requirementsPlaceholder is what the Requirements section holds when
// `milestone new` is given no --requirement; it yields no IDs by design.
func requirementsPlaceholder(n int) string {
	return fmt.Sprintf(`_One line per requirement, its ID in bold: M%d-R1, M%d-R2, … — only
bolded IDs in this section count as requirements, so this placeholder
does not, and neither do IDs written under Goal or Gates._`, n, n)
}

// multiFlag collects a repeatable string flag in the order given.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, "; ") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// titlePrefix matches a title that carries its own milestone number.
var titlePrefix = regexp.MustCompile(`^M(\d+)\s*(?::|—|–|-)\s*`)

// milestoneTitle writes "M<n>: <title>". The CLI derives n, so a title that
// names a different number is refused rather than doubled: the orchestrator
// run titled a milestone "M2 — …" while the CLI counted 3 and created
// "M3: M2 — …", closed as a duplicate (#147). A prefix that agrees is
// stripped.
func milestoneTitle(title string, n int) (string, error) {
	title = strings.TrimSpace(title)
	m := titlePrefix.FindStringSubmatch(title)
	if m == nil {
		return fmt.Sprintf("M%d: %s", n, title), nil
	}
	k, _ := strconv.Atoi(m[1])
	if k != n {
		return "", fmt.Errorf("milestone new: the title says M%d but the next milestone number is %d — drop the prefix; the CLI writes \"M%d: <title>\"", k, n, n)
	}
	rest := strings.TrimSpace(title[len(m[0]):])
	if rest == "" {
		return "", fmt.Errorf("milestone new: the title is only a milestone number")
	}
	return fmt.Sprintf("M%d: %s", n, rest), nil
}

// requirementPrefix matches requirement text that already carries an ID.
var requirementPrefix = regexp.MustCompile(`^\**M\d+-R\d+\**`)

// milestoneBody renders the tracking issue. Each --requirement becomes one
// bold-ID line under ## Requirements, numbered M<n>-R<i> in the order given
// — the section the parser reads, so a coordinator never has to write IDs
// under Goal (#147; #119 findings 19a and 32). Text that brings its own ID
// is refused: two numbering schemes in one body is how #144 happened.
func milestoneBody(goal string, n int, reqs []string) (string, error) {
	if len(reqs) == 0 {
		return fmt.Sprintf(milestoneTemplate, goal, requirementsPlaceholder(n)), nil
	}
	lines := make([]string, 0, len(reqs))
	for i, r := range reqs {
		r = strings.TrimSpace(r)
		if r == "" {
			return "", fmt.Errorf("milestone new: --requirement %d is empty", i+1)
		}
		if requirementPrefix.MatchString(r) {
			return "", fmt.Errorf("milestone new: --requirement %q carries an ID; the CLI numbers requirements M%d-R1, M%d-R2, … in the order given — pass the text only", r, n, n)
		}
		lines = append(lines, fmt.Sprintf("- **M%d-R%d** — %s", n, i+1, r))
	}
	return fmt.Sprintf(milestoneTemplate, goal, strings.Join(lines, "\n")), nil
}

func milestoneNew(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("milestone new", flag.ContinueOnError)
	title := fs.String("title", "", "milestone title (required)")
	goal := fs.String("goal", "_To be written._", "one-paragraph goal")
	var reqs multiFlag
	fs.Var(&reqs, "requirement", "a requirement's text; repeatable, numbered M<n>-R1, R2, … in order")
	dryRun := fs.Bool("dry-run", false, "print the number, title and requirement IDs the milestone would get; create nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *title == "" {
		return fmt.Errorf("milestone new: --title is required")
	}
	c, err := load()
	if err != nil {
		return err
	}
	return runMilestoneNew(c, w, *title, *goal, reqs, *dryRun)
}

// runMilestoneNew numbers, titles and creates the tracking issue. It is an
// API call and nothing else: the verb no longer touches the hub's
// ROADMAP.md — that row is the doc-synthesizer's, added as Done by the
// record PR (.codecrew/roles/doc-synthesizer.md), because a milestone whose tasks
// all live in spokes has no hub PR for an Open row to ride in (#197).
//
// The number is derived twice. Before creating, from the max over two
// listings; after creating, the listings are read again and the number is
// verified to be this issue's alone — the label-filtered listing lagged an
// issue created seconds earlier and three milestones came back as M2 (#195).
func runMilestoneNew(c *ctx, w io.Writer, title, goal string, reqs []string, dryRun bool) error {
	milestones, recent, err := milestoneListings(c)
	if err != nil {
		return err
	}
	n := tracker.NextMilestoneNumber(tracker.Titles(milestones, recent))
	fullTitle, err := milestoneTitle(title, n)
	if err != nil {
		return err
	}
	body, err := milestoneBody(goal, n, reqs)
	if err != nil {
		return err
	}
	if dryRun {
		// The number is the point: it is assigned after the requirements
		// are written, and a closed duplicate still counts toward it — so
		// prose can be written knowing it instead of guessing (M7-R5).
		fmt.Fprintf(w, "would create milestone M%d in %s: %s\n", n, c.hub, fullTitle)
		fmt.Fprintln(w, requirementsNote(tracker.RequirementIDs(body)))
		fmt.Fprintln(w, "dry run: nothing written")
		return nil
	}
	ref, err := c.t.CreateIssue(c.hub, fullTitle, body, []string{"cc:milestone"})
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "created milestone %s (%s)\n", fullTitle, ref)
	body, err = verifyMilestoneNumber(c, w, ref, n, fullTitle, goal, reqs)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, requirementsNote(tracker.RequirementIDs(body)))
	return nil
}

// milestoneListings reads the two listings the milestone number is derived
// from: the label-filtered milestone listing, and the newest issues in the
// hub regardless of label. The second is a cheap guard for the milestone
// the first has not indexed yet; neither is trusted alone (#195).
func milestoneListings(c *ctx) (milestones, recent []tracker.TitledIssue, err error) {
	if milestones, err = c.t.MilestoneIssues(c.hub); err != nil {
		return nil, nil, err
	}
	if recent, err = c.t.RecentIssues(c.hub); err != nil {
		return nil, nil, err
	}
	return milestones, recent, nil
}

// milestoneNumberRepairs bounds the post-create renumbering: each round
// re-reads the listings, and a number still taken after this many rounds is
// refused rather than chased.
const milestoneNumberRepairs = 3

// verifyMilestoneNumber is the post-create check. The listings are read
// again and, when another issue already carries "M<n>:", the new issue is
// renumbered to the next free number — its title and every M<n>-R<k> ID —
// through EditIssue, the verb prints what it did, and the check repeats,
// bounded. A collision that cannot be repaired is refused
// MILESTONE_NUMBER_TAKEN naming both issues and the fix, so two milestones
// never share a prefix unannounced (M10-R2). Repair over refusal: the
// record stays clean without operator work, and the renumbering happens
// before anything cites the number — a task, a plan, a requirement ID —
// so nothing downstream has to be rewritten. Returns the body as it stands
// on GitHub, so the caller reports the IDs the issue actually carries.
func verifyMilestoneNumber(c *ctx, w io.Writer, ref tracker.IssueRef, n int, fullTitle, goal string, reqs []string) (string, error) {
	rest := strings.TrimPrefix(fullTitle, fmt.Sprintf("M%d: ", n))
	body, err := milestoneBody(goal, n, reqs)
	if err != nil {
		return "", err
	}
	for round := 0; ; round++ {
		milestones, recent, err := milestoneListings(c)
		if err != nil {
			return "", fmt.Errorf("milestone new: created %s but could not re-read the listing to check M%d is unique: %w — run gh codecrew status and compare the open milestones' numbers", ref, n, err)
		}
		other := tracker.MilestoneNumberHolder(n, ref, milestones, recent)
		if other == nil {
			fmt.Fprintf(w, "number check: M%d is carried by %s alone\n", n, ref)
			return body, nil
		}
		if round == milestoneNumberRepairs {
			return "", numberTaken(n, ref, *other, "still taken after %d renumberings", round)
		}
		m := tracker.NextMilestoneNumber(tracker.Titles(milestones, recent))
		newTitle := fmt.Sprintf("M%d: %s", m, rest)
		newBody, err := milestoneBody(goal, m, reqs)
		if err != nil {
			return "", err
		}
		if err := c.t.EditIssue(ref, newTitle, newBody); err != nil {
			return "", numberTaken(n, ref, *other, "the renumbering to M%d failed: %v", m, err)
		}
		fmt.Fprintf(w, "renumbered: M%d was already %s (%s), so %s is now %s\n", n, other.Ref, other.Title, ref, newTitle)
		n, body = m, newBody
	}
}

// numberTaken is milestone new's one refusal: the issue exists, the number
// on it is not its own, and the verb could not fix that. Both issues are
// named, and so is the hand repair — the recovery #195 used.
func numberTaken(n int, ref tracker.IssueRef, other tracker.TitledIssue, format string, args ...any) error {
	return refuse("MILESTONE_NUMBER_TAKEN", "M%d is carried by both %s (%s) and the just-created %s; %s — retitle %s to the next free number with gh issue edit --title and rewrite its M%d-R<k> IDs to match, then rerun gh codecrew status", n, other.Ref, other.Title, ref, fmt.Sprintf(format, args...), ref, n)
}

// closeGates, in the order milestone close checks them.
var closeGates = []string{"milestone open", "no gate raised", "tasks closed", "requirements declared", "QA verdicts", "milestone document"}

func milestoneClose(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("milestone close", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "print every gate, the branches both sweeps would delete or keep, and the closing comment; write nothing; exit with the first refusal's code")
	nArg, args := splitLeadingRef(args)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if nArg == "" && fs.NArg() == 1 {
		nArg = fs.Arg(0)
	}
	if nArg == "" || fs.NArg() > 1 {
		return fmt.Errorf("usage: gh codecrew milestone close <milestone number> [--dry-run]")
	}
	n, err := strconv.Atoi(strings.TrimPrefix(nArg, "M"))
	if err != nil {
		return fmt.Errorf("bad milestone number %q", nArg)
	}
	c, err := load()
	if err != nil {
		return err
	}
	p, run, err := planClose(c, n, *dryRun, w)
	if err != nil {
		return err
	}
	if *dryRun {
		p.print(w)
		return p.refusal
	}
	if p.refusal != nil {
		return p.refusal
	}
	return run(w)
}

// planClose evaluates milestone close's gates in order, plans the sweep and
// the closing comment, and writes nothing; run performs them. The
// doc-synthesizer's raw material is printed to w on DOC_MISSING by the live
// verb only — the dry run names the gate.
func planClose(c *ctx, n int, dryRun bool, w io.Writer) (*plan, func(io.Writer) error, error) {
	p := &plan{}
	milestones, err := c.t.OpenMilestones(c.hub)
	if err != nil {
		return nil, nil, err
	}
	var milestone *tracker.Milestone
	for i := range milestones {
		if got, ok := tracker.MilestoneNumber(milestones[i].Title); ok && got == n {
			milestone = &milestones[i]
			break
		}
	}
	var e error
	if milestone == nil {
		e = refuse("NOT_FOUND", "no open milestone M%d in %s", n, c.hub)
	}
	if !p.gate("milestone open", e) {
		return p.stop(closeGates), nil, nil
	}

	// Gate 1: no human gate raised on the milestone issue itself. A
	// requirement-level question is raised there (#200) and once closed
	// under it unseen (#219); it outranks the bookkeeping gates, so it is
	// answered first. The labels come from the REST issues endpoint —
	// OpenMilestones carries none — as task finish's "no gate raised" gate
	// reads the task's (M12-R3).
	labels, err := c.t.IssueLabels(milestone.Ref)
	if err != nil {
		return nil, nil, err
	}
	e = nil
	if tracker.ContainsLabel(labels, tracker.LabelNeedsDecision) {
		e = refuse("MILESTONE_GATED", "%s has %s raised on the milestone issue — a human resolves it with a **Gate resolved:** comment and removes the label", milestone.Ref, tracker.LabelNeedsDecision)
	}
	if !p.gate("no gate raised", e) {
		return p.stop(closeGates), nil, nil
	}

	// Gate 2: every task closed.
	var open []string
	for _, ref := range milestone.Tasks {
		task, err := c.t.Task(ref)
		if err != nil {
			return nil, nil, err
		}
		if !task.Closed {
			open = append(open, fmt.Sprintf("%s (%s)", ref, tracker.InferState(task)))
		}
	}
	e = nil
	if len(open) > 0 {
		e = refuse("OPEN_TASKS", "tasks not closed: %s", strings.Join(open, ", "))
	}
	if !p.gate("tasks closed", e) {
		return p.stop(closeGates), nil, nil
	}

	// Gate 3: the milestone declares requirements where the parser reads
	// them, and they are its own. A close that would verify zero
	// requirements is not a close — numberguess M1 closed over an
	// unsatisfied verdict this way (#144) — and one that counted another
	// milestone's IDs would verify the wrong thing (M13-R6).
	body, err := c.t.IssueBody(milestone.Ref)
	if err != nil {
		return nil, nil, err
	}
	ids, e := requireRequirements(milestone.Ref, n, body)
	if !p.gate("requirements declared", e) {
		return p.stop(closeGates), nil, nil
	}

	// Gate 4: every requirement carries a satisfied QA verdict (a later
	// verdict supersedes an earlier one; only the qa role's holder counts —
	// its routed identity, or the human operator when the role is unrouted).
	comments, err := c.t.Comments(milestone.Ref)
	if err != nil {
		return nil, nil, err
	}
	latest := map[string]string{}
	for _, v := range tracker.ParseVerdicts(comments) {
		if c.holdsRole(v.Author, "qa") {
			latest[v.ID] = v.State
		}
	}
	// A requirement struck by a recorded Decision is terminal whatever the
	// verdicts before or after it say — a verdict is not a scope change —
	// and only the coordinator seat's holder's lines count, each one's
	// link re-verified here, so a line posted by hand is held to the
	// verb's own check (M18-R4). One that fails refuses ahead of the
	// verdicts, so the code points at the real fault.
	states, err := milestoneStrikes(c, milestone, comments)
	if err != nil {
		return nil, nil, err
	}
	struck, unrecorded := struckIDs(ids, states)
	isStruck := map[string]bool{}
	for _, id := range struck {
		isStruck[id] = true
	}
	var missing, unsatisfied []string
	for _, id := range ids {
		state, ok := latest[id]
		switch {
		case isStruck[id]:
		case !ok:
			missing = append(missing, id)
		case state != "satisfied":
			unsatisfied = append(unsatisfied, fmt.Sprintf("%s (%s)", id, state))
		}
	}
	e = nil
	switch {
	case len(unrecorded) > 0:
		e = refuse("DECISION_UNRECORDED", "the latest struck or reinstated line does not verify for: %s", strings.Join(unrecorded, "; "))
	case len(missing) > 0:
		e = refuse("VERDICT_MISSING", "no QA verdict on %s for: %s — dispatch QA (%s)", milestone.Ref, strings.Join(missing, ", "), contractPath("qa"))
	case len(unsatisfied) > 0:
		e = refuse("VERDICT_UNSATISFIED", "latest QA verdict not satisfied for: %s — remedy and re-dispatch QA", strings.Join(unsatisfied, ", "))
	}
	if !p.gate("QA verdicts", e) {
		return p.stop(closeGates), nil, nil
	}
	for _, id := range struck {
		p.note(fmt.Sprintf("struck: %s — decision %s", id, states[id].Decision))
	}
	if len(latest) > 0 && c.rolesConfig().Roles["qa"].Identity.Operator() {
		// Said here, before the document gate, as it always was — a live
		// close refused DOC_MISSING still says it (checky's finding on
		// PR #179); the dry run shows it under the gate.
		note := "note: qa is unrouted — verdicts counted from the human operator holding the role; declare role routing in the hub's " + config.Pointer + " at onboarding (SPEC §5)"
		if dryRun {
			p.note(note)
		} else {
			fmt.Fprintln(w, note)
		}
	}

	// Gather Decision/Deviation raw material for the doc-synthesizer.
	records, summaries, notes, err := gatherRecords(c, milestone)
	if err != nil {
		return nil, nil, err
	}
	if !dryRun {
		for _, note := range notes {
			fmt.Fprintln(w, note)
		}
	}

	// Gate 5: the synthesized milestone document is merged.
	hasDoc, err := c.t.HasMilestoneDoc(c.hub, n)
	if err != nil {
		return nil, nil, err
	}
	e = nil
	if !hasDoc {
		if !dryRun {
			fmt.Fprintf(w, "raw material for docs/milestones/%d-<slug>.md (%d records):\n\n", n, len(records))
			writeRecords(w, records)
			fmt.Fprintf(w, "task PRs (open and merged — their descriptions are the task summaries, read directly, never gathered; SPEC §4):\n")
			for _, line := range summaries {
				fmt.Fprintf(w, "  %s\n", line)
			}
			fmt.Fprintln(w)
		}
		e = docMissing(n, c.hub)
	}
	ok := p.gate("milestone document", e)
	if dryRun {
		for _, note := range notes {
			p.note(note)
		}
	}
	if !ok {
		return p.stop(closeGates), nil, nil
	}

	// Every gate has passed: sweep the tasks' branches — merged or empty
	// ones go, anything else is reported — so the successful close, and its
	// closing comment, carry what was removed (M6-R8). The sweep runs
	// before the close on purpose: it only ever deletes a merged or empty
	// branch, so a close that fails after it loses nothing (#133). Then a
	// second pass over the branches earlier closes left behind, which no
	// later verb ever came back for (#167, M14-R4): same delete conditions,
	// wider candidate set, reported and closing-commented on its own.
	items := planSweep(c.t, milestone)
	stale := planStaleSweep(c.t, milestone, items)
	var wouldDelete, wouldDeleteStale []string
	for _, it := range items {
		switch {
		case it.Note != "":
			p.would("skip: %s", strings.TrimPrefix(it.Note, "note: "))
		case it.Delete:
			wouldDelete = append(wouldDelete, it.Name)
			p.would("delete branch %s (%s)", it.Name, it.Reason)
		default:
			p.would("keep branch %s (%s)", it.Name, it.Reason)
		}
	}
	for _, it := range stale {
		switch {
		case it.Note != "":
			p.would("skip: %s", strings.TrimPrefix(it.Note, "note: "))
		case it.Delete:
			wouldDeleteStale = append(wouldDeleteStale, it.Name)
			p.would("delete stale branch %s (%s)", it.Name, it.Reason)
		default:
			p.would("keep stale branch %s (%s)", it.Name, it.Reason)
		}
	}
	closing := func(swept, sweptStale []string) string {
		comment := fmt.Sprintf("Closed by `gh codecrew milestone close %d`: all %d tasks done, milestone document merged.", n, len(milestone.Tasks))
		if len(struck) > 0 {
			comment += fmt.Sprintf(" Struck by recorded decision: %s.", strings.Join(struck, ", "))
		}
		if len(swept) > 0 {
			comment += fmt.Sprintf(" Swept %d task branch(es): %s.", len(swept), strings.Join(swept, ", "))
		}
		if len(sweptStale) > 0 {
			comment += fmt.Sprintf(" Swept from earlier closes: %s.", strings.Join(sweptStale, ", "))
		}
		return comment
	}
	p.would("close %s (%s) with: %s", milestone.Title, milestone.Ref, closing(wouldDelete, wouldDeleteStale))
	run := func(w io.Writer) error {
		swept := executeSweep(w, c.t, items)
		var sweptStale []string
		if len(stale) > 0 {
			fmt.Fprintln(w, "swept from earlier closes:")
			sweptStale = executeSweep(w, c.t, stale)
		}
		if err := c.t.CloseIssue(milestone.Ref, closing(swept, sweptStale)); err != nil {
			return err
		}
		fmt.Fprintf(w, "closed %s (%s)\n", milestone.Title, milestone.Ref)
		return nil
	}
	return p, run, nil
}

// gatherRecords collects Decision/Deviation records from the milestone
// issue, every task issue in the milestone and each task's PRs (open and
// closed, the merged partial ones included), and lists each task's PRs so
// the doc-synthesizer has the summary pointers without another walk. notes
// say which recorded partial pull requests were left out, and why. PR bodies are never gathered (SPEC §4).
func gatherRecords(c *ctx, m *tracker.Milestone) (records []tracker.Record, summaries, notes []string, err error) {
	// The milestone issue's own records first: a requirement struck by
	// decision, and a requirement question answered at a gate raised
	// there, are recorded on the milestone issue, and the record's
	// requirement table has to see them (M18-R4).
	own, err := c.t.Comments(m.Ref)
	if err != nil {
		return nil, nil, nil, err
	}
	records = append(records, tracker.ExtractRecords(m.Ref, own)...)
	for _, ref := range m.Tasks {
		comments, err := c.t.Comments(ref)
		if err != nil {
			return nil, nil, nil, err
		}
		records = append(records, tracker.ExtractRecords(ref, comments)...)
		prs, err := c.t.ClosingPRs(ref, true)
		if err != nil {
			return nil, nil, nil, err
		}
		// A partial pull request closes nothing, so the task's own trail is
		// what names it (SPEC §4).
		pieces, left, err := mergedPieces(c.t, comments, ref, prs)
		if err != nil {
			return nil, nil, nil, err
		}
		prs = append(pieces, prs...)
		var prRefs []string
		for _, num := range prs {
			prRef := tracker.IssueRef{Repo: ref.Repo, Number: num}
			prComments, err := c.t.Comments(prRef)
			if err != nil {
				return nil, nil, nil, err
			}
			records = append(records, tracker.ExtractRecords(prRef, prComments)...)
			prRefs = append(prRefs, prRef.String())
		}
		if len(prRefs) > 0 {
			summaries = append(summaries, fmt.Sprintf("%s: %s", ref, strings.Join(prRefs, ", ")))
		} else {
			summaries = append(summaries, fmt.Sprintf("%s: no PR", ref))
		}
		notes = append(notes, left...)
	}
	return records, summaries, notes, nil
}

// mergedPieces lists the partial pull requests a task's comments record,
// less the known ones that close it. A comment is anyone's to write, and a
// record can be posted by hand, so GitHub is asked: the pull request must
// have merged and say it is part of the task. One that is not gets a note in
// place of its records; only a read that failed stops the close.
func mergedPieces(t tracker.Tracker, comments []tracker.Comment, task tracker.IssueRef, known []int) (pieces []int, notes []string, err error) {
	for _, n := range tracker.MergedPieces(comments, task) {
		if slices.Contains(known, n) {
			continue
		}
		why := ""
		switch text, err := t.PRText(task.Repo, n); {
		case tracker.NotFound(err):
			why = "is no pull request"
		case err != nil:
			return nil, nil, err
		case !text.Merged:
			why = "has not merged"
		case !text.PartOf(task):
			why = fmt.Sprintf("has no line that starts \"Part of #%d\"", task.Number)
		default:
			pieces = append(pieces, n)
			continue
		}
		notes = append(notes, fmt.Sprintf("note: a comment on %s records #%d as a merged partial pull request, and it %s — its decisions are not gathered; correct the comment or the pull request", task, n, why))
	}
	return pieces, notes, nil
}

func writeRecords(w io.Writer, records []tracker.Record) {
	for _, r := range records {
		label := r.Label
		if label == "" {
			label = r.Kind
		}
		fmt.Fprintf(w, "---\n%s on %s by @%s (%s)\n\n%s\n\n", label, r.Source, r.Author, r.URL, r.Body)
	}
}

// requireRequirements is milestone close's third gate, and returns the IDs
// the verdict gate then tallies. A body whose "## Requirements" section
// yields no bold IDs has nothing to verdict, so the close refuses instead
// of passing vacuously; IDs written anywhere else in the body are not
// requirements (the parser is section-scoped so the template's placeholder
// can never become a phantom requirement). An ID that is not this
// milestone's is refused too: SPEC §4's grammar is M<milestone>-R<k>, and
// counting M12-R3 among M13's requirements would tally a verdict against a
// requirement this close does not own (M13-R6).
func requireRequirements(ref tracker.IssueRef, n int, body string) ([]string, error) {
	ids := tracker.RequirementIDs(body)
	if len(ids) == 0 {
		return nil, refuse("NO_REQUIREMENTS", "the Requirements section of %s yields no bold IDs (bold IDs elsewhere in the body do not count) — put each requirement under ## Requirements as **M<n>-R<k>** and rerun", ref)
	}
	if bad := tracker.MismatchedRequirementIDs(body, n); len(bad) > 0 {
		return ids, requirementIDMismatch(ref, n, bad)
	}
	return ids, nil
}

// requirementIDMismatch is the refusal milestone close and milestone
// evidence share when the Requirements section declares an ID belonging to
// another milestone. The detail names every offending ID and the milestone
// they were read under, because the fix is a hand edit of the issue body.
func requirementIDMismatch(ref tracker.IssueRef, n int, bad []string) error {
	return refuse("REQUIREMENT_ID_MISMATCH", "the Requirements section of %s declares %s that %s not M%d's: %s — a requirement ID is M<milestone>-R<k> (SPEC §4); renumber them to M%d-R<k> or move them to the milestone they belong to",
		ref, plural("ID", len(bad)), isare(len(bad)), n, strings.Join(bad, ", "), n)
}

// requirementIDMismatchNote is status's line for the same condition. status
// reports the board rather than gating it — a mismatch it cannot fix must
// not stop it printing the other milestones' tasks — so it names the code
// the two gating verbs will refuse with instead of refusing itself.
func requirementIDMismatchNote(n int, bad []string) string {
	return fmt.Sprintf("note: %s under ## Requirements %s not M%d's: %s — milestone close and milestone evidence refuse REQUIREMENT_ID_MISMATCH; a requirement ID is M<milestone>-R<k> (SPEC §4)",
		plural("requirement ID", len(bad)), isare(len(bad)), n, strings.Join(bad, ", "))
}

// isare agrees a verb with a count, so a one-ID refusal reads as prose.
func isare(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// requirementsNote is the line new, status and evidence print so the
// section's emptiness is visible long before close refuses over it.
func requirementsNote(ids []string) string {
	if len(ids) == 0 {
		return "note: the Requirements section yields no bold IDs — edit the issue and list each requirement under ## Requirements as **M<n>-R<k>** (IDs elsewhere in the body do not count); milestone close refuses NO_REQUIREMENTS otherwise"
	}
	return fmt.Sprintf("requirements counted: %s (%d)", strings.Join(ids, ", "), len(ids))
}

// docMissing is the close's last refusal. The gate checks that the
// document is on the default branch, not how it got there — deliberately,
// as no verb gates a housekeeping merge (SPEC §4) — so the detail names the
// path the contracts require: the doc-synthesizer's housekeeping PR, with no
// task, reviewed per the reviewer seat's routing and merged by its author.
// It once said "merge its PR" and an orchestrator's coordinator planned a
// by-hand merge with an App that could not (#119 finding 27); then it named
// a record task, the ceremony M18-R7 retired (#349). The owner of the
// review loop is now the PR's author, and the author merges.
func docMissing(n int, hub string) error {
	return refuse("DOC_MISSING", "docs/milestones/%d-*.md not on the default branch of %s — dispatch the doc-synthesizer: it delivers the record as a housekeeping PR with no task (SPEC §4), reviewed as the reviewer seat's routing requires (in pure solo, the operator confirms on the PR), and its author rebase-merges it; then rerun", n, hub)
}
