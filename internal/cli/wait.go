package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/radiusred/gh-codecrew/internal/tracker"
)

// The bounds of task finish --wait (M25-R3, #453).
//
// defaultWaitTimeout is under the hour an App's installation token lives, so
// a seat that mints its token and then finishes is not cut off by the token
// before the limit it did not choose.
//
// firstCheckWait is how long a pull request may report no check at all.
// GitHub takes up to a minute or so to register the checks of a push, and
// just after a push is when the verb is likely to be run; a repository whose
// workflows never report must still be told NO_CHECKS, and soon.
const (
	defaultWaitTimeout = 50 * time.Minute
	checksPoll         = 30 * time.Second
	firstCheckWait     = 2 * time.Minute
	waitReadFailures   = 5
	waitReadLimit      = time.Minute
)

// now and expire are func vars so tests move the clock with the sleeper and
// cut a read off without waiting for it.
var (
	now    = time.Now
	expire = time.After
)

// waitForChecks waits until the checks on watched — the pull request every
// other gate has just passed for — have finished, and returns a fresh plan
// for it: every gate read again, on the head whose checks were watched. It
// writes nothing to GitHub and never touches the branch. since is when the
// verb was called.
//
// Between reads it asks only for the pull request and its comments. Anything
// but its checks changing there ends the wait early and the gates are asked,
// so a withdrawn approval refuses in their words and not at the end of an
// hour. A moved head refuses here: what the caller asked to finish is no
// longer what would merge. So does a failed check, at the read that shows it,
// even if a rerun would turn it green by the next one.
//
// What a person writes on the pull request meanwhile, in a comment, a review
// or an inline thread, refuses too. The
// caller reads the comments right before finishing, because no gate reads an
// operator's request for a new review (SPEC §7, "Reopening a PR"), and the
// wait puts up to an hour between that reading and the merge.
//
// Green has to hold for a poll. A job that needs another one is registered
// only when that one ends, and between the two everything reported is green;
// without the second read the verb would be drawn to exactly that moment. It
// is a margin and not a proof: a job registered later than that is missed.
//
// The limit covers all of it, the reads between the gates and the merge
// included (waited.lastLook): each read gets what is left of it, and what is not on
// its way to GitHub when it runs out is refused.
func waitForChecks(c *ctx, w io.Writer, ref tracker.IssueRef, o finishOptions, watched tracker.PR, since time.Time) (*plan, func(io.Writer) error, error) {
	limit := &waitLimit{start: now(), timeout: o.timeout}
	elapsed := limit.elapsed
	fmt.Fprintf(w, "waiting up to %s for the checks on PR #%d at %s\n", span(o.timeout), watched.Number, shortSHA(watched.HeadSHA))

	comments := &commentWatch{pr: tracker.IssueRef{Repo: watched.Repo, Number: watched.Number}, since: since}
	o.waited = &waited{limit: limit, comments: comments}
	var greenSince time.Time // zero while the last read was not green
	unreported := watched.NoChecks
	outOfTime := func() error {
		switch {
		case !greenSince.IsZero():
			return limit.ranOut(watched, "checks are green, but were not confirmed by a second read and the gates")
		case unreported:
			return limit.ranOut(watched, "has no check reported")
		}
		return limit.ranOut(watched, "checks still running")
	}
	failures := 0
	// failed counts a read that did not answer. A long wait must outlive a
	// network that blinks, and nothing gets past a token GitHub rejects; the
	// refusal it returns ends the wait.
	failed := func(err error) error {
		if errors.Is(err, errOutOfTime) {
			return outOfTime()
		}
		failures++
		if tracker.BadCredentials(err) {
			return limit.tokenRejected(watched, err)
		}
		if failures < waitReadFailures {
			return nil
		}
		if ghErr := unreachable(err); ghErr != nil {
			return ghErr
		}
		return err
	}
	if said, err := comments.read(c.t, limit); err != nil {
		if err := failed(err); err != nil {
			return nil, nil, err
		}
	} else if said != nil {
		return nil, nil, commentedOn(watched, said)
	}

	for {
		if left := limit.left(); left > 0 {
			sleep(min(checksPoll, left))
		}
		if limit.left() <= 0 {
			return nil, nil, outOfTime()
		}

		pr, err := within(limit, func() (tracker.PR, error) { return c.t.PRInfo(watched.Repo, watched.Number) })
		var said *tracker.Comment
		if err == nil {
			if pr.HeadSHA != watched.HeadSHA {
				return nil, nil, headMoved(watched, pr)
			}
			if pr.ChecksFailed {
				return nil, nil, refuse("CHECKS_FAILING", "PR #%d has failing checks", pr.Number)
			}
			said, err = comments.read(c.t, limit)
		}
		if err != nil {
			if err := failed(err); err != nil {
				return nil, nil, err
			}
			greenSince = time.Time{}
			continue
		}
		if said != nil {
			return nil, nil, commentedOn(watched, said)
		}
		unreported = pr.NoChecks
		switch {
		case !pr.ChecksOK:
			greenSince = time.Time{}
		case greenSince.IsZero():
			greenSince = now()
		}
		held := !greenSince.IsZero() && now().Sub(greenSince) >= checksPoll
		gates := o
		if pr.NoChecks && elapsed() >= firstCheckWait {
			gates.wait = false // absence is refused, not waited out
		} else if onlyChecksChanged(watched, pr) && !held && (pr.ChecksOK || pr.ChecksPending || pr.NoChecks) {
			failures = 0
			continue
		}

		// Read as if the verb had just been called: a team's members too,
		// which a run reads once and keeps.
		fresh := *c
		fresh.teams = nil
		next, err := within(limit, func() (planned, error) {
			p, run, err := planFinish(&fresh, ref, gates)
			return planned{p, run}, err
		})
		if err == nil && next.plan.refusal == nil && !next.plan.waiting && held {
			said, err = comments.read(c.t, limit)
		}
		if err != nil {
			if err := failed(err); err != nil {
				return nil, nil, err
			}
			greenSince = time.Time{}
			continue
		}
		failures = 0
		p := next.plan
		// Said ahead of the gate that a new head fails: a stale approval or
		// a check that has not run yet follows from the push. A gate asked
		// before the pull request was read leaves p.pr empty.
		if p.pr.Number != 0 && (p.pr.Number != watched.Number || p.pr.HeadSHA != watched.HeadSHA) {
			return nil, nil, headMoved(watched, p.pr)
		}
		if p.refusal != nil {
			return p, nil, nil
		}
		if said != nil {
			return nil, nil, commentedOn(watched, said)
		}
		watched = p.pr
		if p.waiting {
			greenSince, unreported = time.Time{}, p.pr.NoChecks
			continue
		}
		if !held {
			continue
		}
		fmt.Fprintf(w, "checks finished after %s; every gate read again\n", span(elapsed().Round(time.Second)))
		return p, next.run, nil
	}
}

// planned is what planFinish returns, as one value.
type planned struct {
	plan *plan
	run  func(io.Writer) error
}

// waitLimit is the --timeout of one wait, from its start to the merge
// request. A finish that did not wait has none: nil.
type waitLimit struct {
	start   time.Time
	timeout time.Duration
}

func (l *waitLimit) elapsed() time.Duration { return now().Sub(l.start) }
func (l *waitLimit) left() time.Duration    { return l.timeout - l.elapsed() }

func (l *waitLimit) ranOut(pr tracker.PR, why string) error {
	return refuse("CHECKS_PENDING", "PR #%d %s when the limit of %s ran out — not merged: run the verb again, or give --timeout longer", pr.Number, why, span(l.timeout))
}

func (l *waitLimit) tokenRejected(pr tracker.PR, err error) error {
	return refuse("GH_UNREACHABLE", "GitHub rejected the token after %s of waiting on PR #%d (%v) — an App's installation token lives one hour: mint another with gh codecrew identity token <slug> and run the verb again; nothing was merged", span(l.elapsed().Round(time.Second)), pr.Number, err)
}

// errOutOfTime is a read the limit cut off, or that ended past it.
var errOutOfTime = errors.New("the wait's limit ran out")

// within gives a read what is left of the limit to answer, and never more
// than waitReadLimit. One that hangs is a failed read: it is left behind,
// and what it returns later is dropped. Without a limit it is just the read.
func within[T any](limit *waitLimit, read func() (T, error)) (T, error) {
	if limit == nil {
		return read()
	}
	var none T
	left := limit.left()
	if left <= 0 {
		return none, errOutOfTime
	}
	type answer struct {
		value T
		err   error
	}
	answered := make(chan answer, 1)
	go func() {
		v, err := read()
		answered <- answer{v, err}
	}()
	select {
	case a := <-answered:
		if limit.left() <= 0 {
			return none, errOutOfTime
		}
		return a.value, a.err
	case <-expire(min(left, waitReadLimit)):
		if left <= waitReadLimit {
			return none, errOutOfTime
		}
		return none, fmt.Errorf("GitHub did not answer within %s", span(waitReadLimit))
	}
}

// waited is a wait that ended with every gate passed, and what holds the
// finish to its terms from there to the merge request.
type waited struct {
	limit    *waitLimit
	comments *commentWatch
}

// beforeWriting is asked before each comment the verb posts: the limit holds
// for it, and the comment is the verb's own, not a person's new one.
func (wd *waited) beforeWriting(pr tracker.PR, viewer, body string) error {
	if err := wd.inTime(pr); err != nil {
		return err
	}
	wd.comments.own = append(wd.comments.own, tracker.Comment{Author: viewer, Body: body})
	return nil
}

// inTime is the last thing asked before each request that writes, the merge
// included. No time left is past the limit.
func (wd *waited) inTime(pr tracker.PR) error {
	if wd.limit.left() <= 0 {
		return wd.limit.ranOut(pr, "was ready, but the merge was not requested")
	}
	return nil
}

// explain turns what stopped the finish after the wait into the refusal the
// wait gives for it: the limit, or a token that expired meanwhile.
func (wd *waited) explain(pr tracker.PR, err error) error {
	var r refusal
	switch {
	case errors.As(err, &r): // already said
	case errors.Is(err, errOutOfTime):
		return wd.limit.ranOut(pr, "was ready, but the merge was not requested")
	case err != nil && tracker.BadCredentials(err):
		return wd.limit.tokenRejected(pr, err)
	case err != nil:
		if ghErr := unreachable(err); ghErr != nil {
			return ghErr
		}
	}
	return err
}

// lastLook is stillPasses within the wait's limit, and then what people have
// written on the pull request, read last because no other read shows it. A
// read that fails is not tried again: nothing is merged.
func (wd *waited) lastLook(c *ctx, ref tracker.IssueRef, pr tracker.PR, o finishOptions, path mergePath) error {
	_, err := within(wd.limit, func() (struct{}, error) { return struct{}{}, stillPasses(c, ref, pr, o, path) })
	if err == nil {
		var said *tracker.Comment
		if said, err = wd.comments.read(c.t, wd.limit); said != nil {
			return commentedOn(pr, said)
		}
	}
	return wd.explain(pr, err)
}

// stillPasses reads once more, just before the merge request, everything that
// can have changed since the gates read it and that GitHub will not hold the
// request to: it is pinned to the head and to nothing else. Every finish asks
// it, waited or not. pr is what the gates read, and path what the verb's
// comments say the merge rests on.
//
// What changes after its read, in the moment before GitHub merges, is missed.
func stillPasses(c *ctx, ref tracker.IssueRef, pr tracker.PR, o finishOptions, path mergePath) error {
	task, err := c.t.Task(ref)
	if err != nil {
		return err
	}
	if task.Closed {
		return refuse("CLOSED", "%s was closed since the gates were read", ref)
	}
	if tracker.HasLabel(task, tracker.LabelNeedsDecision) {
		return refuse("GATED", "%s carries %s — a human gate was raised since the gates were read", ref, tracker.LabelNeedsDecision)
	}
	current, err := recheckBase(c.t, pr)
	if err != nil {
		return err
	}
	switch {
	case !current.Open:
		return refuse("NO_PR", "PR #%d is no longer open", pr.Number)
	case current.HeadSHA != pr.HeadSHA:
		return headMoved(pr, current)
	case current.ChecksFailed:
		return refuse("CHECKS_FAILING", "PR #%d has failing checks", pr.Number)
	case !current.ChecksOK:
		return refuse("CHECKS_PENDING", "PR #%d's checks were green and no longer all are — not merged: run the verb again", pr.Number)
	}
	if o.piece != 0 {
		if err := pieceUnchanged(c.t, ref, current); err != nil {
			return err
		}
	}
	fresh := *c
	fresh.teams = nil
	review := readReview(&fresh, current, o)
	switch {
	case review.refused != nil:
		return review.refused
	case !review.onHead && review.stale != nil:
		return review.stale
	case path.approved && !review.approved:
		// The confirmation would stand in for it, and none was posted.
		return refuse("NO_NONDOER_APPROVAL", "PR #%d's approval was withdrawn since the gates were read — run the verb again, so that the operator's confirmation is recorded in its place", pr.Number)
	}
	_, err = mergeGate(current.ReviewDecision, path.admin)
	return err
}

func headMoved(watched, pr tracker.PR) error {
	return refuse("HEAD_MOVED", "the gates passed PR #%d at %s, and what would merge is now PR #%d at %s — have the new head reviewed, then run the verb again", watched.Number, shortSHA(watched.HeadSHA), pr.Number, shortSHA(pr.HeadSHA))
}

func commentedOn(watched tracker.PR, said *tracker.Comment) error {
	return refuse("PR_COMMENTED", "@%s wrote on PR #%d, or edited a comment there, since the verb was called or in the same second: %s — read it, and run the verb again if it does not ask for another review", said.Author, watched.Number, said.URL)
}

// commentWatch finds what people write on a pull request once the verb is
// running: tracker.Discussion lists where.
type commentWatch struct {
	pr    tracker.IssueRef
	since time.Time         // when the verb was called
	known map[string]string // what the first read returned: each text by its URL; nil before it
	own   []tracker.Comment // what the verb itself posted, or is about to
}

// read returns the first new comment by a person, nil when there is none. A
// comment is new when the first read did not have it or had another text, or when it was posted
// or edited after the verb was called: the second catches one that lands while the
// first read is on its way, and is the only one to depend on this machine's
// clock. GitHub gives whole seconds, so one from just before the call, in the
// same second, is new too. Apps report on checks as they finish, and only a person reopens a
// review, so an App's comment is not one.
func (cw *commentWatch) read(t tracker.Tracker, limit *waitLimit) (*tracker.Comment, error) {
	all, err := within(limit, func() ([]tracker.Comment, error) { return t.Discussion(cw.pr) })
	if err != nil {
		return nil, err
	}
	if cw.known == nil {
		cw.known = map[string]string{}
		for _, c := range all {
			cw.known[c.URL] = c.Body
		}
	}
	since := cw.since.Truncate(time.Second) // GitHub's own precision
	for i, c := range all {
		if strings.HasSuffix(c.Author, "[bot]") || cw.isOwn(c) {
			continue
		}
		if text, ok := cw.known[c.URL]; !ok || text != c.Body || !c.Created.Before(since) || !c.Updated.Before(since) {
			return &all[i], nil
		}
	}
	return nil, nil
}

// isOwn recognises a comment the verb posted, by its author and its exact
// text: posting one returns nothing to know it by.
func (cw *commentWatch) isOwn(c tracker.Comment) bool {
	return slices.ContainsFunc(cw.own, func(o tracker.Comment) bool {
		return tracker.SameLogin(o.Author, c.Author) && strings.TrimSpace(o.Body) == strings.TrimSpace(c.Body)
	})
}

// onlyChecksChanged reports whether nothing the other gates read off the
// pull request differs between two reads of the same head.
func onlyChecksChanged(a, b tracker.PR) bool {
	return a.Open == b.Open && a.BaseRef == b.BaseRef && a.ReviewDecision == b.ReviewDecision &&
		slices.Equal(slices.Sorted(slices.Values(a.ApprovedBy)), slices.Sorted(slices.Values(b.ApprovedBy)))
}

// span prints a duration without its zero units: 50m, not 50m0s.
func span(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
