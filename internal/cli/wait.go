package cli

import (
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
// A person's comment posted on the pull request meanwhile refuses too. The
// caller reads the comments right before finishing, because no gate reads an
// operator's request for a new review (SPEC §7, "Reopening a PR"), and the
// wait puts up to an hour between that reading and the merge.
//
// Green has to hold for a poll. A job that needs another one is registered
// only when that one ends, and between the two everything reported is green;
// without the second read the verb would be drawn to exactly that moment. It
// is a margin and not a proof: a job registered later than that is missed.
//
// The limit covers all of it. What is not ready to merge when it runs out is
// refused, also when the last read is what ran past it.
func waitForChecks(c *ctx, w io.Writer, ref tracker.IssueRef, o finishOptions, watched tracker.PR, since time.Time) (*plan, func(io.Writer) error, error) {
	start := now()
	elapsed := func() time.Duration { return now().Sub(start) }
	fmt.Fprintf(w, "waiting up to %s for the checks on PR #%d at %s\n", span(o.timeout), watched.Number, shortSHA(watched.HeadSHA))

	comments := &commentWatch{pr: tracker.IssueRef{Repo: watched.Repo, Number: watched.Number}, since: since}
	failures := 0
	// failed counts a read that did not answer. A long wait must outlive a
	// network that blinks, and nothing gets past a token GitHub rejects; the
	// refusal it returns ends the wait.
	failed := func(err error) error {
		failures++
		if tracker.BadCredentials(err) {
			return refuse("GH_UNREACHABLE", "GitHub rejected the token after %s of waiting on PR #%d (%v) — an App's installation token lives one hour: mint another with gh codecrew identity token <slug> and run the verb again; nothing was merged", span(elapsed().Round(time.Second)), watched.Number, err)
		}
		if failures < waitReadFailures {
			return nil
		}
		if ghErr := unreachable(err); ghErr != nil {
			return ghErr
		}
		return err
	}
	if said, err := comments.read(c.t); err != nil {
		if err := failed(err); err != nil {
			return nil, nil, err
		}
	} else if said != nil {
		return nil, nil, commentedOn(watched, said)
	}

	var greenSince time.Time // zero while the last read was not green
	unreported := watched.NoChecks
	outOfTime := func() error {
		why := "checks still running"
		switch {
		case !greenSince.IsZero():
			why = "checks are green, but not yet confirmed by a second read and the gates,"
		case unreported:
			why = "has no check reported"
		}
		return refuse("CHECKS_PENDING", "PR #%d %s after %s of waiting — run the verb again when they finish, or give --timeout longer", watched.Number, why, span(elapsed().Round(time.Second)))
	}
	for {
		left := o.timeout - elapsed()
		if left <= 0 {
			return nil, nil, outOfTime()
		}
		sleep(min(checksPoll, left))

		pr, err := bounded(func() (tracker.PR, error) { return c.t.PRInfo(watched.Repo, watched.Number) })
		var said *tracker.Comment
		if err == nil {
			if pr.HeadSHA != watched.HeadSHA {
				return nil, nil, headMoved(watched, pr)
			}
			if pr.ChecksFailed {
				return nil, nil, refuse("CHECKS_FAILING", "PR #%d has failing checks", pr.Number)
			}
			said, err = comments.read(c.t)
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
		next, err := bounded(func() (planned, error) {
			p, run, err := planFinish(&fresh, ref, gates)
			return planned{p, run}, err
		})
		if err == nil && next.plan.refusal == nil && !next.plan.waiting && held {
			said, err = comments.read(c.t)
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
		if p.refusal != nil {
			return p, nil, nil
		}
		if p.pr.Number != watched.Number || p.pr.HeadSHA != watched.HeadSHA {
			return nil, nil, headMoved(watched, p.pr)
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
		if elapsed() > o.timeout {
			return nil, nil, outOfTime()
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

// bounded gives a read waitReadLimit to answer. One that hangs is a failed
// read: it is left behind, and what it returns later is dropped.
func bounded[T any](read func() (T, error)) (T, error) {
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
		return a.value, a.err
	case <-expire(waitReadLimit):
		var none T
		return none, fmt.Errorf("GitHub did not answer within %s", span(waitReadLimit))
	}
}

func headMoved(watched, pr tracker.PR) error {
	return refuse("HEAD_MOVED", "the wait was for PR #%d at %s, and what would merge is now PR #%d at %s — have the new head reviewed, then run the verb again", watched.Number, shortSHA(watched.HeadSHA), pr.Number, shortSHA(pr.HeadSHA))
}

func commentedOn(watched tracker.PR, said *tracker.Comment) error {
	return refuse("PR_COMMENTED", "@%s commented on PR #%d after the verb was called: %s — read it, and run the verb again if it does not ask for another review", said.Author, watched.Number, said.URL)
}

// commentWatch finds the comments people post on a pull request once the
// verb is running.
type commentWatch struct {
	pr    tracker.IssueRef
	since time.Time // when the verb was called
	known []string  // the URLs the first read returned
	begun bool
}

// read returns the first new comment by a person, nil when there is none. A
// comment is new when the first read did not have it, or when it was posted
// after the verb was called: the second catches one that lands while the
// first read is on its way, and is the only one to depend on this machine's
// clock. Apps report on checks as they finish, and only a person reopens a
// review, so an App's comment is not one.
func (cw *commentWatch) read(t tracker.Tracker) (*tracker.Comment, error) {
	all, err := bounded(func() ([]tracker.Comment, error) { return t.Comments(cw.pr) })
	if err != nil {
		return nil, err
	}
	if !cw.begun {
		cw.begun = true
		for _, c := range all {
			cw.known = append(cw.known, c.URL)
		}
	}
	since := cw.since.Truncate(time.Second) // GitHub's own precision
	for i, c := range all {
		if strings.HasSuffix(c.Author, "[bot]") {
			continue
		}
		if !slices.Contains(cw.known, c.URL) || !c.Created.Before(since) {
			return &all[i], nil
		}
	}
	return nil, nil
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
