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
)

// now is a func var so tests move the clock with the sleeper.
var now = time.Now

// waitForChecks waits until the checks on watched — the pull request every
// other gate has just passed for — have finished, and returns a fresh plan
// for it: every gate read again, on the head whose checks were watched. It
// writes nothing to GitHub and never touches the branch.
//
// Between reads it asks only for the pull request. Anything but its checks
// changing there ends the wait early and the gates are asked, so a withdrawn
// approval refuses in their words and not at the end of an hour. A moved
// head refuses here: what the caller asked to finish is no longer what would
// merge.
//
// A person's comment posted on the pull request meanwhile refuses too. The
// caller reads the comments right before finishing, because no gate reads an
// operator's request for a new review (SPEC §7, "Reopening a PR"), and the
// wait puts up to an hour between that reading and the merge.
//
// Green is read twice, a poll apart. A job that needs another one is
// registered only when that one ends, and between the two everything
// reported is green; without the second read the verb would be drawn to
// exactly that moment.
func waitForChecks(c *ctx, w io.Writer, ref tracker.IssueRef, o finishOptions, watched tracker.PR) (*plan, func(io.Writer) error, error) {
	start := now()
	waited := func() time.Duration { return now().Sub(start).Round(time.Second) }
	fmt.Fprintf(w, "waiting up to %s for the checks on PR #%d at %s\n", span(o.timeout), watched.Number, shortSHA(watched.HeadSHA))
	prRef := tracker.IssueRef{Repo: watched.Repo, Number: watched.Number}
	before, err := c.t.Comments(prRef)
	if err != nil {
		return nil, nil, err
	}
	settled, failures := false, 0
	for {
		pause := checksPoll
		if left := o.timeout - now().Sub(start); !settled {
			if left <= 0 {
				return nil, nil, refuse("CHECKS_PENDING", "PR #%d checks still running after %s of waiting — run the verb again when they finish, or give --timeout longer", watched.Number, span(waited()))
			}
			pause = min(pause, left)
		}
		sleep(pause)

		var p *plan
		var run func(io.Writer) error
		pr, err := c.t.PRInfo(watched.Repo, watched.Number)
		if err == nil {
			if pr.HeadSHA != watched.HeadSHA {
				return nil, nil, headMoved(watched, pr)
			}
			gates := o
			if onlyChecksChanged(watched, pr) {
				switch {
				case pr.NoChecks && now().Sub(start) >= min(firstCheckWait, o.timeout):
					gates.wait = false // absence is refused, not waited out
				case !pr.ChecksFailed && (pr.ChecksPending || pr.NoChecks):
					settled, failures = false, 0
					continue
				case pr.ChecksOK && !settled:
					settled, failures = true, 0
					continue
				}
			}
			p, run, err = planFinish(c, ref, gates)
		}
		var after []tracker.Comment
		if err == nil && p.refusal == nil && !p.waiting && settled {
			after, err = c.t.Comments(prRef)
		}
		if err != nil {
			// A long wait must outlive a network that blinks, and nothing
			// gets past a token GitHub rejects.
			failures++
			if tracker.BadCredentials(err) {
				return nil, nil, refuse("GH_UNREACHABLE", "GitHub rejected the token after %s of waiting on PR #%d (%v) — an App's installation token lives one hour: mint another with gh codecrew identity token <slug> and run the verb again; nothing was merged", span(waited()), watched.Number, err)
			}
			if failures >= waitReadFailures {
				if ghErr := unreachable(err); ghErr != nil {
					return nil, nil, ghErr
				}
				return nil, nil, err
			}
			settled = false
			continue
		}
		failures = 0
		if p.refusal != nil {
			return p, nil, nil
		}
		if p.pr.Number != watched.Number || p.pr.HeadSHA != watched.HeadSHA {
			return nil, nil, headMoved(watched, p.pr)
		}
		if !p.waiting && settled {
			if said := newFromAPerson(before, after); said != nil {
				return nil, nil, refuse("PR_COMMENTED", "@%s commented on PR #%d during the wait: %s — read it, and run the verb again if it does not ask for another review", said.Author, watched.Number, said.URL)
			}
			fmt.Fprintf(w, "checks finished after %s; every gate read again\n", span(waited()))
			return p, run, nil
		}
		watched, settled = p.pr, !p.waiting
	}
}

// newFromAPerson returns the first comment in after that is not in before
// and that no App wrote: Apps report on checks as they finish, and only a
// person reopens a review.
func newFromAPerson(before, after []tracker.Comment) *tracker.Comment {
	for i, c := range after {
		known := slices.ContainsFunc(before, func(b tracker.Comment) bool { return b.URL == c.URL })
		if !known && !strings.HasSuffix(c.Author, "[bot]") {
			return &after[i]
		}
	}
	return nil
}

func headMoved(watched, pr tracker.PR) error {
	return refuse("HEAD_MOVED", "the wait was for PR #%d at %s, and what would merge is now PR #%d at %s — have the new head reviewed, then run the verb again", watched.Number, shortSHA(watched.HeadSHA), pr.Number, shortSHA(pr.HeadSHA))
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
