package cli

import (
	"cmp"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/radiusred/gh-codecrew/internal/config"
	"github.com/radiusred/gh-codecrew/internal/tracker"
)

const taskTemplate = `## Goal
%s

## Requirements
%s
%s
## Plan
%s

## Ask-the-human points
_None identified yet — the implementer adds any before starting._
`

func taskNew(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("task new", flag.ContinueOnError)
	milestoneArg := fs.String("milestone", "", "milestone number to link into (required)")
	title := fs.String("title", "", "task title (required)")
	goal := fs.String("goal", "_To be written._", "what this task delivers")
	requirements := fs.String("requirements", "None directly.", "comma-separated requirement IDs")
	repo := fs.String("repo", "", "spoke repo for the task (default: current repo)")
	var adopts multiFlag
	fs.Var(&adopts, "adopts", "a backlog issue this task adopts and closes at finish: <ref>[,<ref>]; repeatable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *title == "" || *milestoneArg == "" {
		return fmt.Errorf("task new: --title and --milestone are required")
	}
	n, ok := tracker.MilestoneNumber("M" + strings.TrimPrefix(*milestoneArg, "M") + ":")
	if !ok {
		return fmt.Errorf("bad milestone number %q", *milestoneArg)
	}
	c, err := load()
	if err != nil {
		return err
	}
	target := *repo
	if target == "" {
		target = c.current
	}
	return runTaskNew(c, w, n, target, *title, *goal, *requirements, adopts)
}

// runTaskNew creates the task issue in target, attaches it to milestone
// M<n> as a sub-issue, and records the backlog issues it adopts: the
// ## Adopts section in its body, and a comment on each capture naming the
// task. Adoption is checked before anything is created — a refused verb
// leaves no half-adopted task behind — and recorded on the captures after,
// where a comment that fails is a note: the task exists and its body
// carries the link (#193).
func runTaskNew(c *ctx, w io.Writer, n int, target, title, goal, requirements string, adopts []string) error {
	milestone, err := resolveMilestone(c, w, n)
	if err != nil {
		return err
	}
	adopted, err := resolveAdoptions(c, target, adopts)
	if err != nil {
		return err
	}
	body := fmt.Sprintf(taskTemplate, goal, requirements, tracker.AdoptsBlock(target, adopted), tracker.PlanPlaceholder)
	ref, err := c.t.CreateIssue(target, title, body, []string{tracker.LabelTask})
	if err != nil {
		return err
	}
	if err := c.t.AddSubIssue(milestone.Ref, ref); err != nil {
		return err
	}
	fmt.Fprintf(w, "created task %s as a sub-issue of %s\n", ref, milestone.Ref)
	for _, a := range adopted {
		if err := c.t.Comment(a.Ref, tracker.AdoptionRecord(ref)); err != nil {
			fmt.Fprintf(w, "note: could not comment on %s (%v); the adoption stands in the task body\n", a.Ref, err)
			continue
		}
		fmt.Fprintf(w, "adopts %s — recorded on the capture\n", a.Ref)
	}
	// Whether the task's pull request will have a check to report, said
	// before the task is planned (#391).
	for _, n := range workflowNotes(c.t, target) {
		fmt.Fprintln(w, n)
	}
	return nil
}

// resolveAdoptions reads the --adopts values — repeatable, and each one a
// comma-separated list — against the task's own repo, and checks every ref
// is an open issue. One code covers both ways a ref is not one: it cannot
// be read (no such issue, or none this token can see) or it is closed. The
// check runs before the task is created, so nothing is half-adopted;
// duplicates collapse, order is kept.
func resolveAdoptions(c *ctx, target string, vals []string) ([]tracker.Adoption, error) {
	var adopted []tracker.Adoption
	seen := map[tracker.IssueRef]bool{}
	for _, v := range vals {
		for _, field := range strings.Split(v, ",") {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}
			ref, err := tracker.ParseRef(field, target)
			if err != nil {
				return nil, fmt.Errorf("task new: --adopts %q: %v", field, err)
			}
			if seen[ref] {
				continue
			}
			seen[ref] = true
			issue, err := c.t.Task(ref)
			if err != nil {
				// A GitHub nothing reached is that condition, not a
				// verdict on the ref (SPEC §6, as migrate has it).
				if ghErr := unreachable(err); ghErr != nil {
					return nil, ghErr
				}
				return nil, refuse("ADOPT_NOT_OPEN", "--adopts %s could not be read (%v) — a task adopts an open backlog issue in its own repo, or one named owner/repo#n", ref, err)
			}
			if issue.Closed {
				return nil, refuse("ADOPT_NOT_OPEN", "--adopts %s is closed — a task adopts an open backlog issue, and task finish is what closes the capture it adopted", ref)
			}
			adopted = append(adopted, tracker.Adoption{Ref: ref, Title: issue.Title})
		}
	}
	return adopted, nil
}

// milestoneLookupAttempts bounds how many times task new reads the listings
// for a milestone that is not there yet, and milestoneLookupWait is the
// pause between reads. Three refusals in a row hit a milestone created
// seconds earlier before the fourth call found it (#234); a few seconds is
// the window the listing has been seen to lag by (#195).
const (
	milestoneLookupAttempts = 3
	milestoneLookupWait     = 2 * time.Second
)

// sleep is a func var so tests record the waits instead of taking them.
var sleep = time.Sleep

// resolveMilestone finds the open milestone M<n> in the hub. The open
// milestone listing is label-filtered and eventually consistent: it can lag
// an issue created seconds ago (#195, #234), so a miss is not yet NOT_FOUND.
// The unfiltered newest issues are read for an `M<n>:` title — accepted
// when the issue itself carries cc:milestone and is open — and, failing
// that, the reads repeat after a short wait, bounded. A milestone found by
// either route is reported on w, so the record shows the listing lagged.
func resolveMilestone(c *ctx, w io.Writer, n int) (*tracker.Milestone, error) {
	for attempt := 1; ; attempt++ {
		milestones, err := c.t.OpenMilestones(c.hub)
		if err != nil {
			return nil, err
		}
		for i := range milestones {
			if got, ok := tracker.MilestoneNumber(milestones[i].Title); ok && got == n {
				if attempt > 1 {
					fmt.Fprintf(w, "milestone M%d (%s) appeared in the listing on read %d — the label-filtered listing lags a milestone created seconds ago\n", n, milestones[i].Ref, attempt)
				}
				return &milestones[i], nil
			}
		}
		m, err := recentMilestone(c, n)
		if err != nil {
			return nil, err
		}
		if m != nil {
			fmt.Fprintf(w, "milestone M%d (%s) is not in the open-milestone listing yet, found among the hub's newest issues — the label-filtered listing lags a milestone created seconds ago\n", n, m.Ref)
			return m, nil
		}
		if attempt == milestoneLookupAttempts {
			return nil, refuse("NOT_FOUND", "no open milestone M%d in %s after %d reads of the listing %v apart — the listing can lag a milestone created seconds ago, so retry in a moment if milestone new just created it; gh codecrew status lists the open milestones", n, c.hub, attempt, milestoneLookupWait)
		}
		sleep(milestoneLookupWait)
	}
}

// recentMilestone looks for M<n> among the hub's newest issues regardless
// of label — the second source milestone new reads for the same reason
// (#209). A title match is confirmed on the issue itself: it must carry
// cc:milestone and be open, since the listing is unfiltered and shows
// closed issues too. Nil when there is no such milestone.
func recentMilestone(c *ctx, n int) (*tracker.Milestone, error) {
	recent, err := c.t.RecentIssues(c.hub)
	if err != nil {
		return nil, err
	}
	for _, is := range recent {
		got, ok := tracker.MilestoneNumber(is.Title)
		if !ok || got != n {
			continue
		}
		t, err := c.t.Task(is.Ref)
		if err != nil {
			return nil, err
		}
		if t.Closed || !tracker.ContainsLabel(t.Labels, tracker.LabelMilestone) {
			continue
		}
		return &tracker.Milestone{Ref: is.Ref, Title: is.Title}, nil
	}
	return nil, nil
}

func taskStart(w io.Writer, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: gh codecrew task start <ref>")
	}
	c, err := load()
	if err != nil {
		return err
	}
	ref, err := tracker.ParseRef(args[0], c.current)
	if err != nil {
		return err
	}
	return runTaskStart(c, w, ref)
}

// runTaskStart is the verb itself, separated from the flag and pointer
// reading the way runTaskNew is, so the fakes can drive it.
func runTaskStart(c *ctx, w io.Writer, ref tracker.IssueRef) error {
	task, err := c.t.Task(ref)
	if err != nil {
		return err
	}
	if task.Closed {
		return refuse("CLOSED", "%s is already closed", ref)
	}
	if !tracker.HasLabel(task, tracker.LabelTask) {
		return refuse("NOT_A_TASK", "%s is not labeled cc:task", ref)
	}
	body, err := c.t.IssueBody(ref)
	if err != nil {
		return err
	}
	if !tracker.PlanPresent(body) {
		return refuse("NO_PLAN", "%s has no plan — write the Plan section before starting (SPEC §4)", ref)
	}

	viewer, err := c.t.Viewer()
	if err != nil {
		return err
	}
	// The assignment is a courtesy for humans; the record below is the
	// fact. GitHub will not accept an App as an assignee at all, so for an
	// App-held seat the call was a guaranteed 403 and its note a permanent
	// line of error-shaped output on every start (#287). The routing table
	// now says which callers those are, so the call is not made: crew is
	// exactly "this login is a GitHub App" — a `[bot]` suffix is an App by
	// construction, and a routed seat is one when its row reads `app:`.
	// Nothing is printed either way; not attempting an impossible
	// assignment is not an event.
	if !crewIdentity(c)(viewer) {
		if err := c.t.Assign(ref, viewer); err != nil {
			fmt.Fprintf(w, "note: could not assign @%s (%v)\n", viewer, err)
		}
	}
	// Every start posts the record, so the latest one is the owner task
	// finish holds to (NOT_OWNER) — across a restart or a handover.
	if err := c.t.Comment(ref, tracker.StartRecord(viewer)); err != nil {
		return err
	}

	if role := c.roleFor(viewer); role == "qa" || role == "reviewer" {
		fmt.Fprintf(w, "role %s does not commit (%s); no linked branch created\n", role, contractPath(role))
	} else {
		branch := fmt.Sprintf("task/%d-%s", ref.Number, slug(task.Title))
		if err := c.t.DevelopBranch(ref, branch); err != nil {
			fmt.Fprintf(w, "note: could not create linked branch (%v); create %q manually\n", err, branch)
		} else {
			fmt.Fprintf(w, "linked branch %s created\n", branch)
			fmt.Fprintf(w, "locally: git fetch && git switch %s\n", branch)
		}
		// The policy the task's pull request will meet, said while the
		// missing workflow is still cheap to add (#392).
		for _, n := range startPolicyNotes(c.t, ref.Repo) {
			fmt.Fprintln(w, n)
		}
		// And whether anything will report a check on that pull request
		// at all — task finish refuses NO_CHECKS otherwise (#391).
		for _, n := range workflowNotes(c.t, ref.Repo) {
			fmt.Fprintln(w, n)
		}
	}
	fmt.Fprintf(w, "started %s as @%s\n", ref, viewer)
	return nil
}

func checkpoint(w io.Writer, args []string) error {
	refArg, args := splitLeadingRef(args)
	fs := flag.NewFlagSet("checkpoint", flag.ContinueOnError)
	question := fs.String("question", "", "the judgment call a human must make (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if refArg == "" && fs.NArg() == 1 {
		refArg = fs.Arg(0)
	}
	if *question == "" || refArg == "" {
		return fmt.Errorf("usage: gh codecrew checkpoint <ref> --question \"...\"")
	}
	c, err := load()
	if err != nil {
		return err
	}
	ref, err := tracker.ParseRef(refArg, c.current)
	if err != nil {
		return err
	}
	return raiseGate(w, c, ref, *question)
}

// raiseGate posts the **Gate raised:** comment and applies the label. The
// ref may be a task, a milestone issue or a pull request: a question about
// a requirement has no task to carry it, so it is raised on the milestone
// issue, where status lists the gate and milestone close refuses on it
// (#200, #219); before the first milestone the gate is recorded on the
// scaffold PR (.codecrew/roles/coordinator.md). The labels come from the REST
// issues endpoint, which serves PRs — Task's GraphQL issue query does not
// (checky's finding on PR #218). The comment and the receipt say which of
// the two wordings holds; a PR gets the task's.
func raiseGate(w io.Writer, c *ctx, ref tracker.IssueRef, question string) error {
	labels, err := c.t.IssueLabels(ref)
	if err != nil {
		return err
	}
	onMilestone := tracker.ContainsLabel(labels, tracker.LabelMilestone)
	msg := "**Gate raised:** " + question + "\n\n" +
		"Resolve by replying with a comment starting `**Gate resolved:**` — the decision, " +
		"and the trade-off if one was weighed — then removing the `cc:needs-decision` label. " +
		"The resolution is gathered into the milestone record; "
	if onMilestone {
		msg += "a question about a requirement has no task to carry it, so it is raised here; " +
			"`status` lists this gate beside the tasks' gates and `milestone close` refuses while the label is present."
	} else {
		msg += "`task finish` refuses while the label is present or the gate lacks a resolution comment."
	}
	if err := c.t.Comment(ref, msg); err != nil {
		return err
	}
	// The label is defined before it is applied. Applying one GitHub does
	// not know creates it implicitly, with a generated colour and no
	// description, which is how the first gate in a repository used to
	// look (#267) — so the first gate defines it properly instead. A
	// failure here is a note: the implicit creation still happens on the
	// line below, and the gate is raised either way.
	ensureLabels(w, c.t, ref.Repo, needsDecisionLabel())
	if err := c.t.AddLabel(ref, tracker.LabelNeedsDecision); err != nil {
		return err
	}
	if onMilestone {
		fmt.Fprintf(w, "gate raised on %s (milestone issue) — status lists it and milestone close refuses until a human removes %s\n", ref, tracker.LabelNeedsDecision)
	} else {
		fmt.Fprintf(w, "gate raised on %s — blocked until a human removes %s\n", ref, tracker.LabelNeedsDecision)
	}
	return nil
}

// finishGates, in the order task finish checks them — the dry run prints
// them in this order, refused, ok, not reached or not applicable.
var finishGates = []string{"task open", "no gate raised", "gates resolved", "owner", "closing PR", "base branch", "CI checks", "review", "approval on the current head", "GitHub's required review", "operator confirmation", "bypass actor"}

// pieceGates is the same walk for --piece: the pull request is the one the
// caller named, and it must be part of the task and not its end.
var pieceGates = func() []string {
	gates := slices.Clone(finishGates)
	gates[slices.Index(gates, "closing PR")] = "partial PR"
	return gates
}()

func taskFinish(w io.Writer, args []string) error { return finishArgs(w, args, load) }

// finishArgs reads the command line. load is a parameter so a test can give
// a line that would merge something a project to merge it in.
func finishArgs(w io.Writer, args []string, load func() (*ctx, error)) error {
	refArg, args := splitLeadingRef(args)
	fs := flag.NewFlagSet("task finish", flag.ContinueOnError)
	operatorConfirm := fs.Bool("operator-confirm", false,
		"solo tier: record explicit operator confirmation in place of a non-doer approval")
	bypass := fs.Bool("bypass", false,
		"merge with the ruleset's administrator bypass when GitHub does not count the recorded approval (recorded on the PR)")
	pieceArg := fs.String("piece", "", "merge this pull request, which is only part of the task, and leave the task open")
	wait := fs.Bool("wait", false, "wait for checks that are still running, then read every gate again and merge")
	timeout := fs.Duration("timeout", defaultWaitTimeout, "with --wait: how long to wait before refusing CHECKS_PENDING")
	dryRun := fs.Bool("dry-run", false, "print every gate and what the verb would do; write nothing; exit with the first refusal's code")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if refArg == "" && len(rest) > 0 {
		refArg, rest = rest[0], rest[1:]
	}
	// The flag package stops at the first argument that is no flag, so what
	// follows one too many is unread: a --piece among it would be lost and
	// the whole task finished.
	if len(rest) > 0 {
		return fmt.Errorf("task finish: %q is one argument too many, and nothing after it was read; give one task, before or after all the flags", rest[0])
	}
	if refArg == "" {
		return fmt.Errorf("usage: gh codecrew task finish <ref> [--piece <pr>] [--operator-confirm] [--bypass] [--wait [--timeout <duration>]] [--dry-run]")
	}
	// Whether a flag was given, not whether it says something: a script that
	// passes an empty --piece must not finish the whole task.
	timeoutGiven, pieceGiven := false, false
	fs.Visit(func(f *flag.Flag) {
		timeoutGiven = timeoutGiven || f.Name == "timeout"
		pieceGiven = pieceGiven || f.Name == "piece"
	})
	if pieceGiven && strings.TrimSpace(*pieceArg) == "" {
		return fmt.Errorf("task finish: --piece is empty; give the number of the pull request that is part of the task")
	}
	if timeoutGiven && !*wait {
		return fmt.Errorf("task finish: --timeout is how long --wait waits; give both")
	}
	if *timeout <= 0 {
		return fmt.Errorf("task finish: --timeout must be longer than zero, such as 50m or 1h30m")
	}
	c, err := load()
	if err != nil {
		return err
	}
	ref, err := tracker.ParseRef(refArg, c.current)
	if err != nil {
		return err
	}
	piece := 0
	if pieceGiven {
		pr, err := tracker.ParseRef(*pieceArg, ref.Repo)
		if err != nil {
			return fmt.Errorf("task finish: --piece: %w", err)
		}
		if !strings.EqualFold(pr.Repo, ref.Repo) || pr.Number == 0 {
			return fmt.Errorf("task finish: --piece %s is not a pull request in %s, the task's own repo", *pieceArg, ref.Repo)
		}
		piece = pr.Number
	}
	return runTaskFinish(c, w, ref, finishOptions{piece: piece, operatorConfirm: *operatorConfirm, bypass: *bypass, wait: *wait, timeout: *timeout}, *dryRun)
}

// runTaskFinish is the verb itself, separated from the flag and pointer
// reading so the fakes can drive it.
func runTaskFinish(c *ctx, w io.Writer, ref tracker.IssueRef, o finishOptions, dryRun bool) error {
	called := now()
	p, run, err := planFinish(c, ref, o)
	if err != nil {
		return err
	}
	if dryRun {
		p.print(w)
		return p.refusal
	}
	if p.refusal == nil && p.waiting {
		if p, run, err = waitForChecks(c, w, ref, o, p.pr, called); err != nil {
			return err
		}
	}
	if p.refusal != nil {
		return p.refusal
	}
	return run(w)
}

// crewIdentity reports whether a login is a crew identity — an agent
// acting as itself, which can never waive review or bypass a merge
// (SPEC §6). That is the App-typed holders and nothing else: a `[bot]`
// login is an App by construction, and a routed seat is crew only when
// its row says `app:`. A `user:`- or `team:`-typed holder is a human who
// happens to hold a seat, and keeps --operator-confirm and --bypass; a
// 1.0 table could not say which, so every routed login was called crew.
func crewIdentity(c *ctx) func(login string) bool {
	return func(login string) bool {
		if strings.HasSuffix(login, "[bot]") {
			return true
		}
		role := c.roleFor(login)
		if role == "" {
			return false
		}
		return c.rolesConfig().Roles[role].Identity.Kind == config.KindApp
	}
}

// finishOptions are the flags that change what task finish asks of its
// gates.
type finishOptions struct {
	piece           int // the pull request to merge as part of the task; 0 for the one that closes it
	operatorConfirm bool
	bypass          bool
	wait            bool          // unfinished checks are waited for, not refused
	timeout         time.Duration // how long, with wait
	waited          *waited       // the wait this finish follows, whose terms its merge is held to
}

// planFinish evaluates task finish's gates in order and decides its
// actions without writing anything; run performs them. A non-gate error
// (the API) is returned as such — it is not a refusal.
func planFinish(c *ctx, ref tracker.IssueRef, o finishOptions) (*plan, func(io.Writer) error, error) {
	p := &plan{}
	gates := finishGates
	if o.piece != 0 {
		gates = pieceGates
	}
	crew := crewIdentity(c)
	task, err := c.t.Task(ref)
	if err != nil {
		return nil, nil, err
	}
	var e error
	if task.Closed {
		e = refuse("CLOSED", "%s is already closed", ref)
	}
	if !p.gate("task open", e) {
		return p.stop(gates), nil, nil
	}
	e = nil
	if tracker.HasLabel(task, tracker.LabelNeedsDecision) {
		e = refuse("GATED", "%s has %s raised — a human must resolve it and remove the label", ref, tracker.LabelNeedsDecision)
	}
	if !p.gate("no gate raised", e) {
		return p.stop(gates), nil, nil
	}
	comments, err := c.t.Comments(ref)
	if err != nil {
		return nil, nil, err
	}
	e = nil
	if unresolved := tracker.UnresolvedGates(comments); len(unresolved) > 0 {
		e = refuse("GATE_UNRECORDED", "%d gate(s) on %s lack a resolution record — reply with **Gate resolved:** stating the decision (SPEC §8): %s",
			len(unresolved), ref, unresolved[0].URL)
	}
	if !p.gate("gates resolved", e) {
		return p.stop(gates), nil, nil
	}
	// The seat that started a task finishes it (#165: the coordinator's
	// table once sent "approved → the implementer" regardless of whose
	// PR it was, and the implementer merged the doc-synthesizer's
	// document). The operator's own auth is not exempt — finishing a
	// routed seat's task is the same misattribution; --bypass is the
	// recorded escape hatch, and it stays an operator's act.
	viewer, err := c.t.Viewer()
	if err != nil {
		return nil, nil, err
	}
	ownerBypass := false
	owner := tracker.StartedBy(comments)
	e = nil
	if !sameSeat(owner, viewer, c.roleFor) {
		switch {
		case !o.bypass && owner == "":
			e = refuse("NOT_OWNER", "nothing records a start on %s — the seat that started a task finishes it, and no seat has: run gh codecrew task start %d as the seat doing the work (an assignee is not a start record), or an operator overrides on the record with --bypass (SPEC §8)", ref, ref.Number)
		case !o.bypass:
			e = refuse("NOT_OWNER", "%s was started by @%s, not @%s — the seat that started a task finishes it: dispatch it, hand it over with task start, or an operator overrides on the record with --bypass (SPEC §8)", ref, owner, viewer)
		case crew(viewer):
			e = refuse("CREW_BYPASS", "--bypass requires a human operator; @%s is a crew identity", viewer)
		default:
			ownerBypass = true
		}
	}
	if !p.gate("owner", e) {
		return p.stop(gates), nil, nil
	}

	var pr tracker.PR
	if o.piece != 0 {
		pr, err = c.t.PRInfo(ref.Repo, o.piece)
		if err != nil {
			return nil, nil, err
		}
		p.pr = pr
		if e, err = pieceRefusal(c.t, ref, pr); err != nil {
			return nil, nil, err
		}
		if !p.gate("partial PR", e) {
			return p.stop(gates), nil, nil
		}
	} else {
		prs, err := c.t.ClosingPRs(ref, false)
		if err != nil {
			return nil, nil, err
		}
		e = nil
		if len(prs) == 0 {
			// GitHub reads no closing keyword on a PR into another branch, so
			// one that closes the task in its author's words is looked for
			// before the answer is that there is none.
			if elsewhere := closesFromAnotherBase(c.t, ref); elsewhere != nil {
				p.gate("closing PR", nil)
				p.gate("base branch", elsewhere)
				return p.stop(gates), nil, nil
			}
			e = refuse("NO_PR", "no open PR closes %s", ref)
		}
		if !p.gate("closing PR", e) {
			return p.stop(gates), nil, nil
		}
		pr, err = c.t.PRInfo(ref.Repo, prs[0])
		if err != nil {
			return nil, nil, err
		}
	}
	p.pr = pr
	// The work lands on the default branch or it has not landed: that is the
	// branch the task branch was cut from, the one milestone close compares
	// against, and the one whose rules and review the gates below stand for
	// (M25-R5).
	if e, err = wrongBase(c.t, pr.Repo, pr.Number, pr.BaseRef); err != nil {
		return nil, nil, err
	}
	if !p.gate("base branch", e) {
		return p.stop(gates), nil, nil
	}
	e = nil
	waitFor := ""
	switch {
	case pr.ChecksUnreadable != "":
		// The token could not read the checks at all — a private repo
		// refuses the rollup to an App without the permission, where a
		// public one reads it freely (#198). The App is the viewer.
		e = refuse("NO_CHECKS_PERMISSION", "PR #%d's checks are unreadable by %s: the installation token lacks `%s`, which a private repo requires to read the status check rollup (a public repo reads it without) — add the permission on the App's settings page (Permissions & events → Repository permissions), then accept the change on the installation (Installed GitHub Apps → Configure); GitHub exposes neither through the API (docs/identities.md)", pr.Number, seatName(viewer), pr.ChecksUnreadable)
	case o.wait && pr.NoChecks:
		waitFor = fmt.Sprintf("no check has reported on PR #%d yet", pr.Number)
	case o.wait && pr.ChecksFailed:
		// Said ahead of the checks still running beside it: no wait can
		// turn this green.
		e = refuse("CHECKS_FAILING", "PR #%d has failing checks", pr.Number)
	case o.wait && pr.ChecksPending:
		waitFor = fmt.Sprintf("PR #%d checks still running", pr.Number)
	case pr.NoChecks:
		e = refuse("NO_CHECKS", "PR #%d has no CI checks — the deterministic gate cannot be satisfied by absence (SPEC §8); add a workflow that runs on pull_request, let it report, then re-run (a check reporting `skipping` satisfies the gate, so a docs-only path is a job the workflow skips by `if:`, never `[skip ci]`, which produces no check at all)", pr.Number)
	case pr.ChecksPending:
		e = refuse("CHECKS_PENDING", "PR #%d checks still running", pr.Number)
	case !pr.ChecksOK:
		e = refuse("CHECKS_FAILING", "PR #%d has failing checks", pr.Number)
	}
	if waitFor != "" {
		p.wait("CI checks", waitFor)
	} else if !p.gate("CI checks", e) {
		return p.stop(gates), nil, nil
	}

	review := readReview(c, pr, o)
	if !p.gate("review", review.refused) {
		return p.stop(gates), nil, nil
	}
	// The approval stands for the commit it was made on. What was pushed
	// since is unreviewed, and GitHub withdraws the approval only where a
	// rule tells it to, so the verb holds it to the head itself (M25-R5).
	// It has a code of its own because the act it asks for is: the reviewer
	// goes back for the new commits, where NO_HOLDER_REVIEW asks for a first
	// review. An operator's confirmation is made on the head that merges.
	switch {
	case review.onHead:
		p.gate("approval on the current head", nil)
	case review.confirmed:
		p.na("approval on the current head")
	default:
		p.gate("approval on the current head", review.stale)
		return p.stop(gates), nil, nil
	}
	// Decide the merge path before writing anything: a REVIEW_NOT_COUNTED
	// refusal must land before the operator-confirm comment, or a rerun
	// with --bypass would record the confirmation twice (testy finding on
	// PR #89).
	admin, e := mergeGate(pr.ReviewDecision, o.bypass)
	if !p.gate("GitHub's required review", e) {
		return p.stop(gates), nil, nil
	}

	prRef := tracker.IssueRef{Repo: pr.Repo, Number: pr.Number}
	var posts []string
	if ownerBypass {
		// Recorded before any merge path: the override is the fact, whatever
		// GitHub then does with the merge. A task nobody started is bypassed
		// too, and the record says which of the two it was rather than
		// naming an owner that does not exist.
		started := fmt.Sprintf("%s was started by @%s", ref, owner)
		if owner == "" {
			started = fmt.Sprintf("nothing records a start on %s", ref)
		}
		posts = append(posts, fmt.Sprintf("**Owner bypass:** %s; finished by @%s with --bypass (SPEC §8 — the seat that started a task finishes it; this is the operator's recorded override).", started, viewer))
	}
	if !review.approved {
		// Crew identities can never waive review; a human operator can —
		// including on their own PR, where no distinct principal exists
		// (pure solo tier, SPEC §5) — and the record says so.
		e = nil
		if crew(viewer) {
			e = refuse("SELF_CONFIRM", "--operator-confirm requires a human operator; @%s is a crew identity", viewer)
		}
		if !p.gate("operator confirmation", e) {
			return p.stop(gates), nil, nil
		}
		msg := fmt.Sprintf("**Operator confirmation:** reviewed and accepted by @%s in place of a formal approval (solo tier, SPEC §5).", viewer)
		if viewer == pr.Author {
			msg = fmt.Sprintf("**Operator confirmation:** reviewed and accepted by @%s as both author and operator (pure solo tier, SPEC §5) — no independent principal exists in this project.", viewer)
		}
		posts = append(posts, msg)
	} else {
		p.na("operator confirmation")
	}
	if admin {
		// A bypass is an operator act: crew identities never hold it.
		e = nil
		if crew(viewer) {
			e = refuse("CREW_BYPASS", "--bypass requires a human operator; @%s is a crew identity", viewer)
		}
		if !p.gate("bypass actor", e) {
			return p.stop(gates), nil, nil
		}
		// Worded as the act, not the outcome: GitHub enforces bypass
		// eligibility after this comment posts, and a false "merged"
		// record must not survive a refused bypass (testy finding on
		// PR #89).
		posts = append(posts, fmt.Sprintf("**Merge bypass:** the protocol's review gate is satisfied, but GitHub's "+
			"required-review rule does not count the recorded approvals — approvals count only from "+
			"principals with write access (superseding Decision, radiusred/gh-codecrew#73). Merging with "+
			"the ruleset's administrator bypass as @%s; GitHub enforces eligibility — if this PR remains "+
			"unmerged, the bypass was refused.", viewer))
	} else {
		p.na("bypass actor")
	}
	// The branch policy, read once every gate has passed and only to say
	// what the record should show (#392): a BLOCKED PR whose gates all
	// passed is a merge GitHub will decide — a bypass the caller holds, or
	// a refusal in GitHub's words — and a required check nothing reports is
	// the usual reason. A failed read says nothing; see policy.go.
	var rules []tracker.BranchRule
	rulesRead := false
	if pr.BaseRef != "" {
		if r, err := c.t.BranchRules(pr.Repo, pr.BaseRef); err == nil {
			rules, rulesRead = r, true
		}
	}
	var preMerge []string
	// Unfinished checks block a merge on their own, so while the verb would
	// wait for them the note would say nothing.
	if !admin && !p.waiting && pr.MergeStateStatus == "BLOCKED" {
		line := blockedNote(pr, viewer, rules, rulesRead)
		p.note(line)
		preMerge = append(preMerge, line)
	}
	// The captures this task adopted, read once every gate has passed —
	// the last two of them depend on the flags, so this comes after them
	// and a refused finish pays for none of it.
	// A partial pull request closes none of them: the task still carries them.
	var adopted []adoptItem
	if o.piece == 0 {
		if adopted, err = planAdoptions(c.t, ref); err != nil {
			return nil, nil, err
		}
	}
	// What GitHub's own body parser made of the PR, said before the merge
	// acts on it. GitHub reads the body as prose, so an example ref beside
	// closing language becomes a closing reference the author never wrote —
	// PR #294 carried three, two of them unintended (#303). A note, not a
	// gate: the body is already parsed and merged state is GitHub's to
	// decide, and a refusal here would stop a finish over an issue that is
	// very often already closed. The operator gets the list and the choice.
	// The read is advisory, so its failure is too: every gate has passed by
	// here, and a GraphQL hiccup on an informational line is no reason to
	// abort a merge nothing else objects to. It says what it could not read
	// and names the command that answers it by hand — the same shape
	// `status` uses for its own unreadable listing, and the same principle
	// deleteHead follows after the merge (checky, PR #317).
	var notes []string
	closes, err := c.t.ClosingReferences(pr.Repo, pr.Number)
	if err != nil {
		notes = append(notes, fmt.Sprintf("note: could not read what else PR #%d would close (%v) — check with gh pr view %d --json closingIssuesReferences", pr.Number, err, pr.Number))
	}
	for _, it := range closes {
		if it.Ref.Same(ref) {
			continue
		}
		notes = append(notes, fmt.Sprintf("note: this PR would also close %s (%s) — not the task", it.Ref, it.Title))
	}
	if rulesRead && pr.HeadSHA != "" {
		for _, check := range unreportedChecks(c.t, pr.Repo, requiredChecks(rules), []string{pr.HeadSHA}) {
			notes = append(notes, unreportedNote(pr.BaseRef, check, fmt.Sprintf("PR #%d's head", pr.Number)))
		}
	}
	for _, n := range notes {
		p.remark("%s", n)
	}
	for _, m := range posts {
		p.would("comment on PR #%d: %s", pr.Number, firstLine(m))
	}
	if admin {
		p.would("merge PR #%d via the ruleset's administrator bypass", pr.Number)
	} else if o.piece != 0 {
		p.would("merge PR #%d (rebase)", pr.Number)
	} else {
		p.would("merge PR #%d (rebase); %s closes via its closing keyword", pr.Number, ref)
	}
	if o.piece != 0 {
		p.would("comment on %s: %s", ref, tracker.PieceRecord(prRef, "", viewer))
		p.would("leave %s open", ref)
	}
	for _, it := range adopted {
		if it.Close {
			p.would("close %s (adopted)", it.Ref)
		} else {
			p.would("skip %s: already closed (adopted)", it.Ref)
		}
	}
	if keptHead(pr) {
		p.would("leave head %s: it is in a fork", pr.HeadRef)
	} else if pr.HeadRef != "" {
		p.would("delete head %s", pr.HeadRef)
	}
	// The clone the verb runs in is the other half of the branch's life:
	// the remote head goes above, the local one here (M14-R2, #192). The
	// dry run reads the clone without fetching; run decides again on the
	// merged state.
	planClone(c.t, pr, c.current, false).would(p)
	planned := mergePath{approved: review.approved, admin: admin}
	run := func(w io.Writer) error {
		for _, n := range preMerge {
			fmt.Fprintln(w, n)
		}
		for _, n := range notes {
			fmt.Fprintln(w, n)
		}
		// The merge request can be pinned to a head and not to a base: GitHub
		// merges into whatever the base is when it is asked, on whatever is
		// left of the approval. So what the gates read is read again before
		// anything is written, and once more when comments came between that
		// read and the merge. A finish that waited is held to its limit there,
		// and reads what people wrote meanwhile (waited.lastLook).
		look := func() error {
			if o.waited != nil {
				return o.waited.lastLook(c, ref, pr, o, planned)
			}
			return stillPasses(c, ref, pr, o, planned)
		}
		if err := look(); err != nil {
			return err
		}
		for _, m := range posts {
			if o.waited != nil {
				if err := o.waited.beforeWriting(pr, viewer, m); err != nil {
					return err
				}
			}
			if err := c.t.Comment(prRef, m); err != nil {
				return err
			}
		}
		if len(posts) > 0 {
			if err := look(); err != nil {
				return err
			}
		}
		if o.waited != nil {
			if err := o.waited.inTime(pr); err != nil {
				return err
			}
		}
		if admin {
			if err := c.t.MergePRBypass(pr.Repo, pr.Number, pr.HeadSHA); err != nil {
				return err
			}
			fmt.Fprintf(w, "merged PR #%d via administrator bypass (recorded)\n", pr.Number)
		} else {
			if err := c.t.MergePR(pr.Repo, pr.Number, pr.HeadSHA); err != nil {
				return err
			}
			fmt.Fprintf(w, "merged PR #%d\n", pr.Number)
		}
		merge := &mergeCommit{t: c.t, pr: prRef}
		if o.piece != 0 {
			recordPiece(w, c.t, ref, merge, viewer)
		} else {
			confirmTaskClosed(w, c.t, ref, merge)
			closeAdopted(w, c.t, ref, merge, adopted)
		}
		deleteHead(w, c.t, pr)
		planClone(c.t, pr, c.current, true).run(w)
		return nil
	}
	return p, run, nil
}

// pieceUnchanged asks pieceRefusal again just before the merge: a closing
// keyword added since the gates would close a task that is not finished.
func pieceUnchanged(t tracker.Tracker, task tracker.IssueRef, current tracker.PR) error {
	refused, err := pieceRefusal(t, task, current)
	return cmp.Or(err, refused)
}

// pieceRefusal is the gate --piece puts in place of "closing PR": the pull
// request is open, says it is part of the task, and would close no issue. The
// first return is the refusal, the second a read that failed — which stops
// the verb, since what cannot be read cannot be ruled out.
func pieceRefusal(t tracker.Tracker, task tracker.IssueRef, pr tracker.PR) (refused, err error) {
	if !pr.Open {
		state := "closed without merging"
		if pr.Merged {
			state = "already merged"
		}
		return refuse("NO_PR", "PR #%d is %s — --piece merges an open pull request that is part of %s", pr.Number, state, task), nil
	}
	text, err := t.PRText(pr.Repo, pr.Number)
	if err != nil {
		return nil, err
	}
	closes, err := t.ClosingReferences(pr.Repo, pr.Number)
	if err != nil {
		return nil, err
	}
	// Asked before the link, because a pull request that closes the task is
	// the task's last one and only wants the other form of the verb. Any
	// other issue is refused too: a part finishes nothing, and what it would
	// close may be a capture the unfinished task has adopted.
	would := text.Closes(pr.Repo)
	for _, it := range closes {
		would = append(would, it.Ref)
	}
	const how = "a closing keyword in its body or in a commit message, or a link made on GitHub"
	if slices.ContainsFunc(would, task.Same) {
		return refuse("PIECE_CLOSES_ISSUE", "PR #%d would close %s: %s — if it is the task's last pull request, run gh codecrew task finish %s without --piece; if it is not, take the closing reference out", pr.Number, task, how, task), nil
	}
	if len(would) > 0 {
		return refuse("PIECE_CLOSES_ISSUE", "PR #%d would close %s: %s — a pull request that is only part of a task closes nothing: take the closing reference out", pr.Number, would[0], how), nil
	}
	if text.Truncated {
		return refuse("PIECE_TOO_LONG", "GitHub does not list all of PR #%d's commits (it stops at 250), so a closing keyword in one of the rest cannot be ruled out — split it, or squash its commits", pr.Number), nil
	}
	if !text.PartOf(task) {
		return refuse("PIECE_UNLINKED", "PR #%d does not say it is part of %s — its body needs a line of plain text that starts \"Part of #%d\"", pr.Number, task, task.Number), nil
	}
	return nil, nil
}

// recordPiece puts the merge of a partial pull request on the task's own
// trail and says the task is still open. The merge has happened, so nothing
// here refuses: a record that cannot be posted is a note carrying its text.
func recordPiece(w io.Writer, t tracker.Tracker, task tracker.IssueRef, merge *mergeCommit, viewer string) {
	sha, err := merge.read()
	if err != nil {
		fmt.Fprintf(w, "note: could not read %s's merge commit (%v); the record goes without it\n", merge.pr, err)
	}
	record := tracker.PieceRecord(merge.pr, sha, viewer)
	if err := t.Comment(task, record); err != nil {
		fmt.Fprintf(w, "note: could not record the merge on %s (%v); post it by hand: %s\n", task, err, record)
	} else {
		fmt.Fprintf(w, "recorded on %s\n", task)
	}
	switch issue, err := t.Task(task); {
	case err != nil:
		fmt.Fprintf(w, "note: could not read %s back after the merge (%v); it should still be open\n", task, err)
	case issue.Closed:
		fmt.Fprintf(w, "note: %s is closed after the merge of a pull request that is only part of it; reopen it by hand\n", task)
	default:
		fmt.Fprintf(w, "%s stays open\n", task)
	}
}

// adoptItem is one capture a task adopted and what the finish does with
// it after the merge: close it, or report that it is already closed.
type adoptItem struct {
	Ref   tracker.IssueRef
	Close bool
}

// planAdoptions reads the task body's ## Adopts section and decides,
// writing nothing, what becomes of each capture — the plan the dry run
// prints and the live finish executes. A capture whose state cannot be
// read is planned as a close: the attempt costs one call, and its failure
// is a note after a merge that has already happened, where a refusal would
// be a lie. Only reading the task body itself is an error, and it is
// raised before the merge.
func planAdoptions(t tracker.Tracker, task tracker.IssueRef) ([]adoptItem, error) {
	body, err := t.IssueBody(task)
	if err != nil {
		return nil, err
	}
	var items []adoptItem
	for _, ref := range tracker.AdoptedRefs(body, task.Repo) {
		item := adoptItem{Ref: ref, Close: true}
		if issue, err := t.Task(ref); err == nil && issue.Closed {
			item.Close = false
		}
		items = append(items, item)
	}
	return items, nil
}

// readBackAttempts bounds how many times task finish reads an issue back
// after the merge, and readBackWait is the pause between reads: GitHub
// closes a task on its closing keyword asynchronously, so the first read
// can beat it. Four reads two seconds apart give it about six seconds
// before the verb says the task is still open (#386).
const (
	readBackAttempts = 4
	readBackWait     = 2 * time.Second
)

// readBack reads an issue's state after the merge until it reads closed,
// at most readBackAttempts times readBackWait apart. It reports whether
// the issue closed; err is set only when no read succeeded at all, so an
// issue that read open and then failed to read is reported open.
func readBack(t tracker.Tracker, ref tracker.IssueRef) (closed bool, err error) {
	read := false
	for attempt := 1; ; attempt++ {
		issue, rerr := t.Task(ref)
		switch {
		case rerr != nil:
			err = rerr
		case issue.Closed:
			return true, nil
		default:
			read = true
		}
		if attempt == readBackAttempts {
			if read {
				return false, nil
			}
			return false, err
		}
		sleep(readBackWait)
	}
}

// mergeCommit reads the commit a merge left on the base branch once, when
// something after the merge first needs it — a capture's closing comment
// or a note about an issue left open — and never when nothing does.
type mergeCommit struct {
	t    tracker.Tracker
	pr   tracker.IssueRef
	done bool
	sha  string
	err  error
}

func (m *mergeCommit) read() (string, error) {
	if !m.done {
		m.sha, m.err = m.t.MergeCommit(m.pr.Repo, m.pr.Number)
		m.done = true
	}
	return m.sha, m.err
}

// byHand is the instruction a still-open issue's note ends with: the
// comment that closes it names the pull request and, when it can be read,
// the merge commit.
func (m *mergeCommit) byHand() string {
	if sha, err := m.read(); err == nil && sha != "" {
		return fmt.Sprintf("close it by hand with a comment naming PR #%d and %s", m.pr.Number, sha)
	}
	return fmt.Sprintf("close it by hand with a comment naming PR #%d and its merge commit", m.pr.Number)
}

// confirmTaskClosed reads the task back after the merge instead of
// asserting that its closing keyword closed it: on davison/md-notes#231
// GitHub did not act on a closing reference present at merge time, and
// nothing noticed until status (#386). A task still open is a `note:`,
// not a refusal — the merge happened and the output must say so. The verb
// does not close the task itself: that changes what it writes and needs
// SPEC text (#407).
func confirmTaskClosed(w io.Writer, t tracker.Tracker, task tracker.IssueRef, merge *mergeCommit) {
	closed, err := readBack(t, task)
	switch {
	case closed:
		fmt.Fprintf(w, "%s closed\n", task)
	case err != nil:
		fmt.Fprintf(w, "note: could not read %s back after the merge (%v); if it is still open, %s\n", task, err, merge.byHand())
	default:
		fmt.Fprintf(w, "note: %s is still open after the merge: GitHub did not act on the closing reference; %s\n", task, merge.byHand())
	}
}

// closeAdopted closes the captures the task adopted, after the merge has
// happened and been reported. Nothing here refuses: the merge is done, so
// an already-closed capture and one that cannot be closed are both `note:`
// lines naming what a human would have to do (#193). The closing comment
// names the commit the merge left where it can be read. Each capture it
// closes is read back the way the task is, and reported closed only once
// it reads so (#386).
func closeAdopted(w io.Writer, t tracker.Tracker, task tracker.IssueRef, merge *mergeCommit, items []adoptItem) {
	if len(items) == 0 {
		return
	}
	pr := merge.pr
	sha, err := merge.read()
	switch {
	case err != nil:
		fmt.Fprintf(w, "note: could not read %s's merge commit (%v); the captures below are closed without naming it\n", pr, err)
	case sha == "":
		fmt.Fprintf(w, "note: GitHub reports no merge commit for %s yet; the captures below are closed without naming it\n", pr)
	}
	for _, it := range items {
		if !it.Close {
			fmt.Fprintf(w, "note: %s was already closed (adopted by %s)\n", it.Ref, task)
			continue
		}
		if err := t.CloseIssue(it.Ref, tracker.AdoptionClose(task, pr, sha)); err != nil {
			fmt.Fprintf(w, "note: could not close %s (%v); close it by hand\n", it.Ref, err)
			continue
		}
		closed, err := readBack(t, it.Ref)
		switch {
		case closed:
			fmt.Fprintf(w, "closed %s (adopted by %s)\n", it.Ref, task)
		case err != nil:
			fmt.Fprintf(w, "note: could not read %s back after closing it (%v; adopted by %s); if it is still open, %s\n", it.Ref, err, task, merge.byHand())
		default:
			fmt.Fprintf(w, "note: %s is still open after the close (adopted by %s): GitHub did not act on it; %s\n", it.Ref, task, merge.byHand())
		}
	}
}

// seatName names the identity a refusal is about: the App behind a
// `[bot]` login by its slug, anyone else by their login.
func seatName(viewer string) string {
	if slug, ok := strings.CutSuffix(viewer, "[bot]"); ok {
		return "App " + slug
	}
	return "@" + viewer
}

// reviewState is what the review gates make of one read of the pull request.
type reviewState struct {
	refused   error // no approval that counts, on any commit, and no confirmation in its place
	stale     error // the one that counts is on another commit
	onHead    bool  // an approval that counts is on the head
	confirmed bool  // the operator's confirmation may stand in for one
	approved  bool  // someone but the author approved the head, whether or not it counts
}

func readReview(c *ctx, pr tracker.PR, o finishOptions) (r reviewState) {
	// The model-review mandate (#73 Decision): where a distinct principal
	// holds the reviewer seat, that holder's approving review is the gate —
	// other approvals coexist but do not satisfy it, and the solo
	// confirmation cannot stand in for a holder that exists.
	nonAuthor := func(login string) bool { return login != pr.Author }
	counts, confirmable := nonAuthor, true
	reviewerHolder, holderErr := holder(c.rolesConfig().Roles, "reviewer")
	if holderErr == nil && !reviewerHolder.Operator() {
		counts, confirmable = func(login string) bool { return c.holdsRole(login, "reviewer") }, false
	}
	r.onHead = anyLogin(pr.ApprovedBy, counts)
	stale, isStale := staleApproval(pr, counts)
	r.confirmed = confirmable && o.operatorConfirm
	r.approved = anyLogin(pr.ApprovedBy, nonAuthor)
	switch {
	case r.onHead || r.confirmed:
	case isStale:
		r.stale = approvalStale(pr, stale)
	case !confirmable:
		r.refused = refuse("NO_HOLDER_REVIEW", "PR #%d has no approving review from the reviewer role's holder (%s) — the role defines whose review counts; dispatch the reviewer (docs/identities.md)", pr.Number, reviewerHolder)
	default:
		r.refused = refuse("NO_NONDOER_APPROVAL", "PR #%d has no approving review from a non-author (solo tier: rerun with --operator-confirm)", pr.Number)
	}
	return r
}

// mergePath is how the plan decided to merge: what its comments record.
type mergePath struct {
	approved bool // on a non-author's approval, so with no confirmation posted
	admin    bool // through the ruleset's administrator bypass
}

// mergeGate decides the merge path from GitHub's own review decision,
// after the protocol's review gate has passed. REVIEW_REQUIRED means the
// platform will refuse the normal merge — the protocol refuses first, with
// the supported paths, unless the operator asked for the recorded bypass.
func mergeGate(reviewDecision string, bypass bool) (admin bool, err error) {
	if reviewDecision != "REVIEW_REQUIRED" {
		return false, nil
	}
	if !bypass {
		return false, refuse("REVIEW_NOT_COUNTED",
			"GitHub's required-review rule is not satisfied by the recorded approvals — approvals count "+
				"only from principals with write access, so a read-only App's review and an operator "+
				"confirmation do not (superseding Decision, radiusred/gh-codecrew#73). Either a non-author "+
				"human approves on the reviewer's recommendation, grant the reviewer App write access so its "+
				"approvals count, or rerun with --bypass if the ruleset lists you as a bypass actor")
	}
	return true, nil
}

// anyLogin reports whether any of logins counts, by the review gate's own
// rule for whose approval does: the reviewer role's holder per the routing
// table where one exists (the mandate half of the model-review Decision on
// #73), any non-author otherwise.
func anyLogin(logins []string, counts func(login string) bool) bool {
	for _, login := range logins {
		if counts(login) {
			return true
		}
	}
	return false
}

// staleApproval finds an approval that would have satisfied the review gate
// had it been made on the PR's current head: counts says whose would.
func staleApproval(pr tracker.PR, counts func(login string) bool) (tracker.Approval, bool) {
	for _, a := range pr.StaleApprovals {
		if counts(a.Login) {
			return a, true
		}
	}
	return tracker.Approval{}, false
}

// approvalStale is the refusal for an approval that is not known to be on
// the head.
func approvalStale(pr tracker.PR, a tracker.Approval) error {
	on := "is on " + shortSHA(a.Commit)
	if a.Commit == "" {
		on = "names no commit"
	}
	return refuse("APPROVAL_STALE", "PR #%d's approval by @%s %s, and its head is now %s — an approval counts for the commit it was given on: send the PR back to the reviewer for an approval of the current head", pr.Number, a.Login, on, shortSHA(pr.HeadSHA))
}

// wrongBase is the refusal for a PR whose base is not its repo's default
// branch, nil when it is; the second return is a read that failed. The
// command it names carries the repo, because the verb may be run from
// another one of the project's, where the same number is another PR.
func wrongBase(t tracker.Tracker, repo string, number int, base string) (refused, err error) {
	info, err := t.RepoInfo(repo)
	if err != nil {
		return nil, err
	}
	if base == info.DefaultBranch {
		return nil, nil
	}
	return refuse("WRONG_BASE", "PR #%d merges into %q, not %s's default branch %q — a task lands on the default branch: change the base (gh pr edit %d --repo %s --base %s), then have the PR reviewed against it", number, base, repo, info.DefaultBranch, number, repo, shellQuote(info.DefaultBranch)), nil
}

// recheckBase reads the PR's base again just before the merge, pr being what
// the gates read. The base must still be the default branch and still be the
// branch they read: when the default branch and the PR move together, the new
// base is the default one and nothing has looked at its diff, checks or rules.
func recheckBase(t tracker.Tracker, pr tracker.PR) (current tracker.PR, err error) {
	if current, err = t.PRInfo(pr.Repo, pr.Number); err != nil {
		return current, err
	}
	refused, err := wrongBase(t, pr.Repo, pr.Number, current.BaseRef)
	if err != nil {
		return current, err
	}
	if refused == nil && current.BaseRef != pr.BaseRef {
		return current, refuse("WRONG_BASE", "PR #%d now merges into %q, and the gates read it against %q — not merged: run the verb again, so that they are read against the new base", pr.Number, current.BaseRef, pr.BaseRef)
	}
	return current, refused
}

// closesFromAnotherBase finds an open PR whose body says it closes the task
// and whose base is not the default branch, and returns the refusal for it.
// It only explains a finish that is already refused, so a listing it cannot
// read leaves the refusal as NO_PR.
func closesFromAnotherBase(t tracker.Tracker, task tracker.IssueRef) error {
	prs, err := t.OpenPRs(task.Repo)
	if err != nil {
		return nil
	}
	for _, pr := range prs {
		if !tracker.SaysItCloses(pr.Body, task) {
			continue
		}
		if refused, err := wrongBase(t, task.Repo, pr.Number, pr.BaseRef); err == nil && refused != nil {
			return refused
		}
	}
	return nil
}

// splitLeadingRef pulls a leading positional ref off the args so verbs
// accept both "<ref> --flag" and "--flag <ref>" orders (stdlib flag stops
// parsing at the first positional).
// sameSeat reports whether viewer may finish a task owner started: the
// same login, or the same routed seat — a role held by a GitHub team is
// held by any member, so a teammate finishing a teammate's task is the
// seat finishing its own. An owner who has since left the team resolves
// to no role and no longer matches: the task is handed over by running
// task start again (latest record wins) or finished by the operator with
// --bypass on the record.
//
// An empty owner is not a pass. Until 2.0 it was — first because
// StartedBy fell back to the assignee, then because "nothing recorded"
// read as "nobody to hold anyone to". With the fallback deleted (M13-R7)
// an unstarted task has no owner at all, and the gate that says who
// finishes a task cannot be satisfied by a task nobody started: the
// caller runs task start first. The refusal names that, not an owner.
func sameSeat(owner, viewer string, roleFor func(string) string) bool {
	if owner == "" {
		return false
	}
	if tracker.SameLogin(owner, viewer) {
		return true
	}
	role := roleFor(owner)
	return role != "" && role == roleFor(viewer)
}

func splitLeadingRef(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func slug(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return s
}
