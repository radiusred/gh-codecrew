package cli

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/radiusred/gh-codecrew/internal/config"
	"github.com/radiusred/gh-codecrew/internal/tracker"
)

// fakeClock makes the sleeper move the clock, and returns the time slept.
func fakeClock(t *testing.T) *time.Duration {
	t.Helper()
	var slept time.Duration
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prevSleep, prevNow := sleep, now
	sleep = func(d time.Duration) { slept += d }
	now = func() time.Time { return base.Add(slept) }
	t.Cleanup(func() { sleep, now = prevSleep, prevNow })
	return &slept
}

// runningFinish passes every gate but the checks, which are still running.
func runningFinish() *finishFake {
	f := cleanFinish()
	setChecks(f, "running")
	return f
}

func setChecks(f *finishFake, state string) {
	f.pr.NoChecks = state == "none"
	f.pr.ChecksPending = state == "running" || state == "failed beside running"
	f.pr.ChecksFailed = state == "failed beside running" || state == "failed"
	f.pr.ChecksOK = state == "green"
}

func finishWaiting(f *finishFake, roles map[string]config.Role, o finishOptions) (string, error) {
	o.wait = true
	if o.timeout == 0 {
		o.timeout = defaultWaitTimeout
	}
	var buf bytes.Buffer
	err := runTaskFinish(finishCtx(f, roles), &buf, f.task.Ref, o, false)
	return buf.String(), err
}

func wantRefused(t *testing.T, f *finishFake, err error, code string) {
	t.Helper()
	var r refusal
	if !errors.As(err, &r) || r.Code != code {
		t.Errorf("err = %v, want refused[%s]", err, code)
	}
	if len(f.writes) != 0 || len(f.merged) != 0 {
		t.Errorf("a refused wait wrote %v, asked for merges of %v", f.writes, f.merged)
	}
}

// The checks finish while the verb waits: it merges, pinned to the head it
// watched, once green has been read twice.
func TestWaitMergesWhenTheChecksFinish(t *testing.T) {
	slept := fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n == 4 {
			setChecks(f, "green")
		}
		return nil
	}
	out, err := finishWaiting(f, crewRoles, finishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.merged) != 1 || f.merged[0] != "abc" {
		t.Errorf("merged %v, want the watched head once", f.merged)
	}
	// Reads 2, 3 and 4 a poll apart, and one more poll to read green again.
	if *slept != 4*checksPoll {
		t.Errorf("waited %v, want %v", *slept, 4*checksPoll)
	}
	for _, want := range []string{"waiting up to 50m for the checks on PR #9 at abc\n", "checks finished after 2m; every gate read again\n", "merged PR #9\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// Green once is not finished: a job that needs another registers only when
// that one ends.
func TestWaitReadsGreenTwice(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		setChecks(f, map[int]string{1: "running", 2: "green", 3: "running"}[n])
		if n > 3 {
			setChecks(f, "failed")
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	wantRefused(t, f, err, "CHECKS_FAILING")
}

// Checks that are already green are not waited for.
func TestWaitWithNothingToWaitFor(t *testing.T) {
	slept := fakeClock(t)
	f := cleanFinish()
	out, err := finishWaiting(f, crewRoles, finishOptions{})
	if err != nil || len(f.merged) != 1 {
		t.Fatalf("err %v, merged %v", err, f.merged)
	}
	if *slept != 0 || strings.Contains(out, "waiting") {
		t.Errorf("slept %v:\n%s", *slept, out)
	}
}

// Every other gate is asked before any waiting starts, those that come
// after the checks included.
func TestWaitRefusesAtOnceWhenAnotherGateFails(t *testing.T) {
	for code, spoil := range map[string]func(*finishFake){
		"GATED":              func(f *finishFake) { f.task.Labels = append(f.task.Labels, tracker.LabelNeedsDecision) },
		"NOT_OWNER":          func(f *finishFake) { f.viewer = "myorg-reviewy[bot]" },
		"WRONG_BASE":         func(f *finishFake) { f.pr.BaseRef = "other" },
		"CHECKS_FAILING":     func(f *finishFake) { setChecks(f, "failed beside running") },
		"NO_HOLDER_REVIEW":   func(f *finishFake) { f.pr.ApprovedBy = nil },
		"REVIEW_NOT_COUNTED": func(f *finishFake) { f.pr.ReviewDecision = "REVIEW_REQUIRED" },
		"APPROVAL_STALE": func(f *finishFake) {
			f.pr.ApprovedBy, f.pr.StaleApprovals = nil, []tracker.Approval{{Login: "myorg-reviewy[bot]", Commit: "0ld"}}
		},
	} {
		slept := fakeClock(t)
		f := runningFinish()
		spoil(f)
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		wantRefused(t, f, err, code)
		if *slept != 0 {
			t.Errorf("%s: waited %v first", code, *slept)
		}
	}
}

// What goes wrong during the wait ends it at the read that shows it.
func TestWaitStopsWhenThingsChange(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		change     func(*finishFake)
	}{
		{"a check fails", "CHECKS_FAILING", func(f *finishFake) { setChecks(f, "failed beside running") }},
		{"the head moves", "HEAD_MOVED", func(f *finishFake) { f.pr.HeadSHA = "def" }},
		{"the head moves and is green", "HEAD_MOVED", func(f *finishFake) { f.pr.HeadSHA = "def"; setChecks(f, "green") }},
		{"the approval is dismissed", "NO_HOLDER_REVIEW", func(f *finishFake) { f.pr.ApprovedBy = nil }},
		{"the PR is closed", "NO_PR", func(f *finishFake) { f.pr.Open = false; f.prs = nil }},
		{"the base changes", "WRONG_BASE", func(f *finishFake) { f.pr.BaseRef = "other" }},
	} {
		slept := fakeClock(t)
		f := runningFinish()
		f.onRead = func(n int) error {
			if n == 3 {
				tc.change(f)
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		t.Log(tc.name)
		wantRefused(t, f, err, tc.code)
		if *slept != 2*checksPoll {
			t.Errorf("%s: noticed after %v, want %v", tc.name, *slept, 2*checksPoll)
		}
	}
}

// What the pull request does not show — a gate raised on the task — is read
// with every other gate before the merge.
func TestWaitReadsEveryGateAgain(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n == 3 {
			setChecks(f, "green")
			f.task.Labels = append(f.task.Labels, tracker.LabelNeedsDecision)
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	wantRefused(t, f, err, "GATED")
}

// No gate reads an operator's request to review the pull request again, so a
// person's comment posted during the wait hands the merge back to the caller.
func TestWaitStopsForAPersonsComment(t *testing.T) {
	for _, tc := range []struct {
		author, code string
	}{
		{"davison", "PR_COMMENTED"},
		{"codecov[bot]", ""},
	} {
		fakeClock(t)
		f := runningFinish()
		f.prComments = []tracker.Comment{{Author: "davison", URL: "https://github.com/o/r/pull/9#issuecomment-1"}}
		f.onRead = func(n int) error {
			if n == 3 {
				setChecks(f, "green")
				f.prComments = append(f.prComments, tracker.Comment{Author: tc.author, URL: "https://github.com/o/r/pull/9#issuecomment-2"})
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		if tc.code == "" {
			if err != nil || len(f.merged) != 1 {
				t.Errorf("%s: err %v, merged %v", tc.author, err, f.merged)
			}
			continue
		}
		wantRefused(t, f, err, tc.code)
		if !strings.Contains(err.Error(), "#issuecomment-2") {
			t.Errorf("the refusal does not link the new comment: %v", err)
		}
	}
}

// What a person writes outside the conversation counts too, and so does an
// edit to what was there; what was there and has not changed does not.
func TestWaitReadsTheWholeDiscussion(t *testing.T) {
	old := tracker.Comment{Author: "davison", Body: "Looks fine.", URL: "#pullrequestreview-1"}
	edited := old
	edited.Body = "Please reopen this PR for a full review."
	for name, tc := range map[string]struct {
		then []tracker.Comment
		code string
	}{
		"nothing new":   {[]tracker.Comment{old}, ""},
		"a new review":  {[]tracker.Comment{old, {Author: "davison", URL: "#pullrequestreview-2"}}, "PR_COMMENTED"},
		"an edit":       {[]tracker.Comment{edited}, "PR_COMMENTED"},
		"an App's":      {[]tracker.Comment{old, {Author: "codecov[bot]", URL: "#discussion_r3"}}, ""},
		"one withdrawn": {nil, ""},
	} {
		fakeClock(t)
		f := runningFinish()
		f.reviews = []tracker.Comment{old}
		f.onRead = func(n int) error {
			if n == 3 {
				setChecks(f, "green")
				f.reviews = tc.then
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		t.Log(name)
		if tc.code != "" {
			wantRefused(t, f, err, tc.code)
		} else if err != nil || len(f.merged) != 1 {
			t.Errorf("err %v, merged %v", err, f.merged)
		}
	}
}

// An edit made after the call can be in the first read already, whose text is
// then nothing to compare with: the time of the edit tells.
func TestWaitSeesAnEditItsFirstReadReturns(t *testing.T) {
	for edited, code := range map[time.Duration]string{time.Second: "PR_COMMENTED", 0: "PR_COMMENTED", -time.Minute: ""} {
		fakeClock(t)
		f := runningFinish()
		f.reviews = []tracker.Comment{{Author: "davison", Body: "Please reopen this PR.", URL: "#discussion_r1", Created: now().Add(-time.Hour), Updated: now().Add(edited)}}
		f.onRead = func(n int) error {
			if n == 3 {
				setChecks(f, "green")
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		if code != "" {
			wantRefused(t, f, err, code)
		} else if err != nil || len(f.merged) != 1 {
			t.Errorf("edited %v before the call: err %v, merged %v", -edited, err, f.merged)
		}
	}
}

// Comments that cannot be read are not taken for silence.
func TestWaitNeedsThePullRequestsComments(t *testing.T) {
	for name, at := range map[string]int{"before the wait": 1, "after it": 3} {
		fakeClock(t)
		f := runningFinish()
		f.onRead = func(n int) error {
			if n == 3 {
				setChecks(f, "green")
			}
			if n == at {
				f.prCommentsErr = errors.New("HTTP 502")
			}
			return nil
		}
		if _, err := finishWaiting(f, crewRoles, finishOptions{}); err == nil || len(f.merged) != 0 {
			t.Errorf("%s: err %v, merged %v", name, err, f.merged)
		}
	}
}

// A head that moves between the last read of the checks and the gates.
func TestWaitRefusesAHeadThatMovesUnderTheLastRead(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n == 2 {
			setChecks(f, "green")
		}
		if n == 4 { // the gates' own read, after two green ones
			f.pr.HeadSHA = "def"
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	wantRefused(t, f, err, "HEAD_MOVED")
}

// An approval added during the wait changes nothing the gates object to.
func TestWaitGoesOnAfterAHarmlessChange(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n == 3 {
			f.pr.ApprovedBy = append(f.pr.ApprovedBy, "passerby")
		}
		if n == 6 {
			setChecks(f, "green")
		}
		return nil
	}
	if _, err := finishWaiting(f, crewRoles, finishOptions{}); err != nil || len(f.merged) != 1 {
		t.Errorf("err %v, merged %v", err, f.merged)
	}
}

func TestWaitTimesOut(t *testing.T) {
	for _, limit := range []time.Duration{10 * time.Second, 5 * time.Minute, defaultWaitTimeout} {
		slept := fakeClock(t)
		f := runningFinish()
		_, err := finishWaiting(f, crewRoles, finishOptions{timeout: limit})
		wantRefused(t, f, err, "CHECKS_PENDING")
		if *slept != limit {
			t.Errorf("limit %v: waited %v", limit, *slept)
		}
	}
}

// Just after a push nothing has reported yet, which is waited for; a
// repository where nothing ever reports is told so in minutes, not at the
// limit.
func TestWaitForTheFirstCheck(t *testing.T) {
	slept := fakeClock(t)
	f := runningFinish()
	setChecks(f, "none")
	f.onRead = func(n int) error {
		if n == 3 {
			setChecks(f, "green")
		}
		return nil
	}
	if _, err := finishWaiting(f, crewRoles, finishOptions{}); err != nil || len(f.merged) != 1 {
		t.Errorf("err %v, merged %v", err, f.merged)
	}

	*slept = 0
	f = runningFinish()
	setChecks(f, "none")
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	wantRefused(t, f, err, "NO_CHECKS")
	if *slept != firstCheckWait {
		t.Errorf("waited %v for a first check, want %v", *slept, firstCheckWait)
	}
}

// A network that blinks does not end a long wait; one that stays down does,
// and an expired token ends it at once.
func TestWaitAndFailedReads(t *testing.T) {
	network := errors.New("gh pr: error connecting to api.github.com")
	fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n > 1 && n < 1+waitReadFailures {
			return network
		}
		if n > waitReadFailures {
			setChecks(f, "green")
		}
		return nil
	}
	if _, err := finishWaiting(f, crewRoles, finishOptions{}); err != nil || len(f.merged) != 1 {
		t.Errorf("a blink: err %v, merged %v", err, f.merged)
	}

	for want, readErr := range map[int]error{
		1 + waitReadFailures: network,
		2:                    errors.New("gh pr: HTTP 401: Bad credentials (https://api.github.com/graphql)"),
	} {
		f = runningFinish()
		f.onRead = func(n int) error {
			if n > 1 {
				return readErr
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		wantRefused(t, f, err, "GH_UNREACHABLE")
		if f.prReads != want {
			t.Errorf("%v: %d reads, want %d", readErr, f.prReads, want)
		}
	}
}

// The operator's confirmation is posted with the merge, not before the wait.
func TestWaitConfirmsOnlyWhenItMerges(t *testing.T) {
	fakeClock(t)
	solo := func() *finishFake {
		f := runningFinish()
		f.viewer, f.pr.Author, f.pr.ApprovedBy, f.pr.ReviewDecision = "davison", "davison", nil, ""
		f.comments = []tracker.Comment{{Author: "davison", Body: tracker.StartRecord("davison")}}
		return f
	}
	f := solo()
	_, err := finishWaiting(f, nil, finishOptions{operatorConfirm: true})
	wantRefused(t, f, err, "CHECKS_PENDING")

	f = solo()
	f.onRead = func(n int) error {
		if n == 2 {
			setChecks(f, "green")
		}
		return nil
	}
	if _, err := finishWaiting(f, nil, finishOptions{operatorConfirm: true}); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) < 2 || !strings.HasPrefix(f.writes[0], "comment: **Operator confirmation:**") || f.writes[1] != "merge" {
		t.Errorf("wrote %v", f.writes)
	}
}

// The dry run waits for nothing: it says what the verb would wait for, and
// what would follow.
func TestWaitDryRun(t *testing.T) {
	slept := fakeClock(t)
	f := runningFinish()
	f.pr.MergeStateStatus = "BLOCKED" // which running checks are enough to cause
	var buf bytes.Buffer
	o := finishOptions{wait: true, timeout: defaultWaitTimeout}
	if err := runTaskFinish(finishCtx(f, crewRoles), &buf, f.task.Ref, o, true); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"gate CI checks: would wait — PR #9 checks still running\n", "gate review: ok\n", "would merge PR #9"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("lacks %q:\n%s", want, buf.String())
		}
	}
	if *slept != 0 || len(f.writes) != 0 || strings.Contains(buf.String(), "BLOCKED") {
		t.Errorf("slept %v, wrote %v:\n%s", *slept, f.writes, buf.String())
	}
}

// Without --wait nothing changes: unfinished checks refuse at their own
// gate, a failure beside them included, and nothing after it is asked.
func TestFinishWithoutWaitStillRefusesAtOnce(t *testing.T) {
	for state, code := range map[string]string{"running": "CHECKS_PENDING", "failed beside running": "CHECKS_PENDING", "failed": "CHECKS_FAILING", "none": "NO_CHECKS"} {
		slept := fakeClock(t)
		f := cleanFinish()
		setChecks(f, state)
		f.pr.ApprovedBy = nil
		wantRefused(t, f, runTaskFinish(finishCtx(f, crewRoles), io.Discard, f.task.Ref, finishOptions{}, false), code)
		if *slept != 0 {
			t.Errorf("%s: slept %v", state, *slept)
		}
	}
}

func TestTimeoutNeedsWaitAndALimit(t *testing.T) {
	for want, args := range map[string][]string{
		"give both":        {"7", "--timeout", "5m"},
		"longer than zero": {"7", "--wait", "--timeout", "0s"},
	} {
		if err := taskFinish(io.Discard, args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestSpan(t *testing.T) {
	for d, want := range map[time.Duration]string{50 * time.Minute: "50m", time.Hour: "1h", 90 * time.Minute: "1h30m", 90 * time.Second: "1m30s", 10 * time.Second: "10s", 0: "0s", 10 * time.Hour: "10h"} {
		if got := span(d); got != want {
			t.Errorf("span(%v) = %q, want %q", d, got, want)
		}
	}
}

// Membership of a team that holds the reviewer seat is read again after the
// wait: a member removed meanwhile approved, and no longer counts.
func TestWaitReadsTheReviewerTeamAgain(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	f.team = []string{"alice"}
	f.pr.ApprovedBy = []string{"alice"}
	roles := maps.Clone(crewRoles)
	roles["reviewer"] = config.Role{Identity: config.Identity{Kind: config.KindTeam, Value: "myorg/review"}}
	f.onRead = func(n int) error {
		if n == 2 {
			setChecks(f, "green")
			f.team = nil
		}
		return nil
	}
	_, err := finishWaiting(f, roles, finishOptions{})
	wantRefused(t, f, err, "NO_HOLDER_REVIEW")
}

// A failure is refused at the read that shows it, though the next would be
// green again.
func TestWaitKeepsAFailureItSaw(t *testing.T) {
	for _, state := range []string{"failed", "failed beside running"} {
		slept := fakeClock(t)
		f := runningFinish()
		f.onRead = func(n int) error {
			setChecks(f, "green")
			switch n {
			case 1:
				setChecks(f, "running")
			case 3:
				setChecks(f, state)
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		wantRefused(t, f, err, "CHECKS_FAILING")
		if *slept != 2*checksPoll {
			t.Errorf("%s: noticed after %v", state, *slept)
		}
	}
}

// Green has to hold from one read to the next: a check that runs again
// starts the count over, also when something else changed at that read.
func TestWaitStartsTheGreenCountOver(t *testing.T) {
	for _, alsoApproved := range []bool{false, true} {
		slept := fakeClock(t)
		f := runningFinish()
		f.onRead = func(n int) error {
			switch n {
			case 1:
			case 3:
				setChecks(f, "running")
				if alsoApproved {
					f.pr.ApprovedBy = []string{"myorg-reviewy[bot]", "passerby"}
				}
			default:
				setChecks(f, "green")
			}
			return nil
		}
		if _, err := finishWaiting(f, crewRoles, finishOptions{}); err != nil || len(f.merged) != 1 {
			t.Fatalf("err %v, merged %v", err, f.merged)
		}
		if *slept != 4*checksPoll {
			t.Errorf("merged after %v, want green at 90s and still at 120s", *slept)
		}
	}
}

// The limit covers the second green read, and a read that runs past it.
func TestWaitMergesNothingPastTheLimit(t *testing.T) {
	slept := fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n > 1 {
			setChecks(f, "green")
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{timeout: 5 * time.Second})
	wantRefused(t, f, err, "CHECKS_PENDING")
	if *slept != 5*time.Second {
		t.Errorf("waited %v: %v", *slept, err)
	}

	// Green once, and no time left to see it hold.
	*slept = 0
	f.prReads = 0
	setChecks(f, "running")
	_, err = finishWaiting(f, crewRoles, finishOptions{timeout: 40 * time.Second})
	wantRefused(t, f, err, "CHECKS_PENDING")
	if *slept != 40*time.Second || !strings.Contains(err.Error(), "are green, but") {
		t.Errorf("waited %v: %v", *slept, err)
	}

	// The gates' own read is slow, and ends after the limit.
	*slept = 0
	f = runningFinish()
	f.onRead = func(n int) error {
		if n > 1 {
			setChecks(f, "green")
		}
		if n == 4 {
			*slept += 45 * time.Second
		}
		return nil
	}
	_, err = finishWaiting(f, crewRoles, finishOptions{timeout: 90 * time.Second})
	wantRefused(t, f, err, "CHECKS_PENDING")
}

// The limit is not the time a first check is given: inside that time, a
// pull request with no check is still waiting for one.
func TestWaitLimitIsNotTheFirstCheckGrace(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	setChecks(f, "none")
	_, err := finishWaiting(f, crewRoles, finishOptions{timeout: 5 * time.Second})
	wantRefused(t, f, err, "CHECKS_PENDING")
	if !strings.Contains(err.Error(), "no check reported") {
		t.Errorf("err = %v", err)
	}
}

// A read that never answers is a failed read, not an endless wait.
func TestWaitLeavesAReadThatHangs(t *testing.T) {
	fakeClock(t)
	hang := make(chan struct{})
	prev := expire
	var given []time.Duration
	expire = func(d time.Duration) <-chan time.Time {
		given = append(given, d)
		return prev(20 * time.Millisecond)
	}
	t.Cleanup(func() { close(hang); expire = prev })
	f := runningFinish()
	f.onComments = func() { <-hang }
	_, err := finishWaiting(f, crewRoles, finishOptions{timeout: 30 * time.Second})
	wantRefused(t, f, err, "CHECKS_PENDING")
	if len(given) != 1 || given[0] != 30*time.Second {
		t.Errorf("reads given %v, want what is left of the limit", given)
	}

	f = runningFinish()
	f.onComments = func() { <-hang }
	if _, err := finishWaiting(f, crewRoles, finishOptions{}); err == nil || !strings.Contains(err.Error(), "did not answer within 1m") || len(f.merged) != 0 {
		t.Errorf("err %v, merged %v", err, f.merged)
	}
}

// A comment that lands while the first read of them is on its way is in what
// that read returns, and is still new.
func TestWaitSeesACommentPostedAsItStarts(t *testing.T) {
	slept := fakeClock(t)
	f := runningFinish()
	f.prComments = []tracker.Comment{{Author: "davison", URL: "u1", Created: now().Add(-time.Minute)}}
	f.onComments = func() {
		if len(f.prComments) == 1 {
			f.prComments = append(f.prComments, tracker.Comment{Author: "davison", URL: "u2", Created: now()})
		}
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	wantRefused(t, f, err, "PR_COMMENTED")
	if *slept != 0 || !strings.Contains(err.Error(), "u2") {
		t.Errorf("after %v: %v", *slept, err)
	}
}

// A comment ends the wait at the next read, while the checks still run.
func TestWaitSeesACommentWhileTheChecksRun(t *testing.T) {
	slept := fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n == 3 {
			f.prComments = []tracker.Comment{{Author: "davison", URL: "u"}}
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	wantRefused(t, f, err, "PR_COMMENTED")
	if *slept != 2*checksPoll {
		t.Errorf("noticed after %v", *slept)
	}
}

// The gates take reads of their own, and a comment can land during them.
func TestWaitSeesACommentPostedDuringTheLastGates(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n > 1 {
			setChecks(f, "green")
		}
		if n == 4 {
			f.prComments = []tracker.Comment{{Author: "davison", URL: "u"}}
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	wantRefused(t, f, err, "PR_COMMENTED")
}

// Every read between the first and the merge is held to the limit: the first
// read of the comments, and the last look at the pull request, before the
// comments the verb posts and between them and the merge.
func TestWaitHoldsTheReadsAroundTheGatesToTheLimit(t *testing.T) {
	slept := fakeClock(t)
	f := runningFinish()
	f.onComments = func() { *slept += 2 * time.Second }
	_, err := finishWaiting(f, crewRoles, finishOptions{timeout: time.Second})
	wantRefused(t, f, err, "CHECKS_PENDING")
	if f.prReads != 1 {
		t.Errorf("%d reads of the pull request, want the gates' one", f.prReads)
	}

	for _, tc := range []struct {
		name   string
		bypass bool
		slowAt int
		wrote  int
	}{
		{"the ordinary merge", false, 5, 0},
		{"before the bypass comments", true, 5, 0},
		{"after the bypass comments", true, 6, 2},
	} {
		*slept = 0
		f, o := runningFinish(), finishOptions{timeout: 70 * time.Second, bypass: tc.bypass}
		if tc.bypass {
			f.viewer, f.pr.ReviewDecision = "davison", "REVIEW_REQUIRED"
		}
		f.onRead = func(n int) error {
			if n > 1 {
				setChecks(f, "green")
			}
			if n == tc.slowAt { // 1 plan, 2 and 3 polls, 4 the gates, then the last looks
				*slept += 20 * time.Second
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, o)
		var r refusal
		if !errors.As(err, &r) || r.Code != "CHECKS_PENDING" || !strings.Contains(r.Detail, "limit of 1m10s") {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if len(f.merged) != 0 || len(f.writes) != tc.wrote {
			t.Errorf("%s: merges %v, writes %v", tc.name, f.merged, f.writes)
		}
	}
}

// The last look before the merge reads the checks and the head as well, and
// what it shows is not merged past.
func TestWaitHeedsTheLastLook(t *testing.T) {
	for name, tc := range map[string]struct {
		code   string
		change func(*finishFake)
	}{
		"a failed check":       {"CHECKS_FAILING", func(f *finishFake) { setChecks(f, "failed") }},
		"one failed, one runs": {"CHECKS_FAILING", func(f *finishFake) { setChecks(f, "failed beside running") }},
		"a check runs again":   {"CHECKS_PENDING", func(f *finishFake) { setChecks(f, "running") }},
		"the head moved":       {"HEAD_MOVED", func(f *finishFake) { f.pr.HeadSHA = "def" }},
		"the base moved":       {"WRONG_BASE", func(f *finishFake) { f.pr.BaseRef = "other" }},
		"the PR was closed":    {"NO_PR", func(f *finishFake) { f.pr.Open = false }},
		"approval withdrawn":   {"NO_HOLDER_REVIEW", func(f *finishFake) { f.pr.ApprovedBy = []string{"passerby"} }},
		"approval gone stale": {"APPROVAL_STALE", func(f *finishFake) {
			f.pr.ApprovedBy, f.pr.StaleApprovals = nil, []tracker.Approval{{Login: "myorg-reviewy[bot]", Commit: "0ld"}}
		}},
		"GitHub stops counting it": {"REVIEW_NOT_COUNTED", func(f *finishFake) { f.pr.ReviewDecision = "REVIEW_REQUIRED" }},
		"a person comments": {"PR_COMMENTED", func(f *finishFake) {
			f.prComments = []tracker.Comment{{Author: "davison", URL: "u"}}
		}},
	} {
		fakeClock(t)
		f := runningFinish()
		f.onRead = func(n int) error {
			if n > 1 {
				setChecks(f, "green")
			}
			if n == 5 {
				tc.change(f)
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		t.Log(name)
		wantRefused(t, f, err, tc.code)
	}
}

// The task is read at the last look too: a gate a human raised, or a close.
func TestWaitReadsTheTaskAtTheLastLook(t *testing.T) {
	for code, change := range map[string]func(*finishFake){
		"GATED":  func(f *finishFake) { f.task.Labels = append(f.task.Labels, tracker.LabelNeedsDecision) },
		"CLOSED": func(f *finishFake) { f.task.Closed = true },
	} {
		fakeClock(t)
		f := runningFinish()
		f.onRead = func(n int) error {
			if n > 1 {
				setChecks(f, "green")
			}
			if n == 4 { // the gates read the task before this
				change(f)
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		wantRefused(t, f, err, code)
	}
}

// readyToBypass passes every gate after a wait, for an operator whose
// finish posts two comments first.
func readyToBypass() *finishFake {
	f := runningFinish()
	f.viewer, f.pr.ReviewDecision = "davison", "REVIEW_REQUIRED"
	f.onRead = func(n int) error {
		if n > 1 {
			setChecks(f, "green")
		}
		return nil
	}
	return f
}

// The verb's own comments are a person's by their author, and do not stop
// it; the operator's next words under the same login do.
func TestWaitTellsItsOwnCommentsFromTheOperators(t *testing.T) {
	fakeClock(t)
	f := readyToBypass()
	if _, err := finishWaiting(f, crewRoles, finishOptions{bypass: true}); err != nil || len(f.merged) != 1 || len(f.prComments) != 2 {
		t.Errorf("err %v, merged %v, comments %v", err, f.merged, f.prComments)
	}

	f = readyToBypass()
	f.onComment = func() {
		if len(f.prComments) == 2 {
			f.prComments = append(f.prComments, tracker.Comment{Author: "davison", Body: "Review it all again.", URL: "reopen"})
		}
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{bypass: true})
	if err == nil || !strings.Contains(err.Error(), "refused[PR_COMMENTED]") || !strings.Contains(err.Error(), "reopen") || len(f.merged) != 0 {
		t.Errorf("err %v, merged %v", err, f.merged)
	}
}

// A comment that uses up the limit is the last thing the verb writes.
func TestWaitWritesNothingPastTheLimit(t *testing.T) {
	slept := fakeClock(t)
	f := readyToBypass()
	f.onComment = func() { *slept += 20 * time.Second }
	_, err := finishWaiting(f, crewRoles, finishOptions{bypass: true, timeout: 70 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "refused[CHECKS_PENDING]") {
		t.Errorf("err = %v", err)
	}
	if len(f.writes) != 1 || len(f.merged) != 0 {
		t.Errorf("wrote %v, merged %v", f.writes, f.merged)
	}
}

// Finishing on an approval posts no confirmation, so --operator-confirm does
// not stand in for one withdrawn at the last look: nothing would record it.
func TestWaitDoesNotConfirmWithoutARecord(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	f.viewer, f.pr.ApprovedBy, f.pr.ReviewDecision = "davison", []string{"passerby"}, ""
	f.comments = []tracker.Comment{{Author: "davison", Body: tracker.StartRecord("davison")}}
	f.onRead = func(n int) error {
		if n > 1 {
			setChecks(f, "green")
		}
		if n == 5 {
			f.pr.ApprovedBy = nil
		}
		return nil
	}
	_, err := finishWaiting(f, nil, finishOptions{operatorConfirm: true})
	wantRefused(t, f, err, "NO_NONDOER_APPROVAL")
}

// A read that hangs at the last look ends the verb, and merges nothing.
func TestWaitLeavesALastLookThatHangs(t *testing.T) {
	fakeClock(t)
	hang := make(chan struct{})
	prev := expire
	expire = func(time.Duration) <-chan time.Time { return prev(200 * time.Millisecond) }
	t.Cleanup(func() { close(hang); expire = prev })
	f := runningFinish()
	f.onRead = func(n int) error {
		if n > 1 {
			setChecks(f, "green")
		}
		if n == 5 {
			<-hang
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	if err == nil || !strings.Contains(err.Error(), "did not answer within 1m") || len(f.merged) != 0 || len(f.writes) != 0 {
		t.Errorf("err %v, merged %v, wrote %v", err, f.merged, f.writes)
	}
}

// No time left is out of time, for the last read of the comments too, which
// is the last thing before either merge call.
func TestWaitMergesNothingAtTheLimitItself(t *testing.T) {
	for _, bypass := range []bool{false, true} {
		slept := fakeClock(t)
		f := runningFinish()
		wrote := 0
		if bypass {
			f, wrote = readyToBypass(), 2
		}
		last := 0
		f.onRead = func(n int) error {
			if n > 1 {
				setChecks(f, "green")
			}
			last = n
			return nil
		}
		f.onComments = func() {
			if last == 5 && !bypass || last == 6 {
				*slept = 70 * time.Second
			}
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{bypass: bypass, timeout: 70 * time.Second})
		if err == nil || !strings.Contains(err.Error(), "refused[CHECKS_PENDING]") || len(f.merged) != 0 || len(f.writes) != wrote {
			t.Errorf("bypass %v: err %v, merged %v, wrote %v", bypass, err, f.merged, f.writes)
		}
	}
}

// inTime asks again whatever the reads before it found.
func TestWaitedIsOutOfTimeAtZero(t *testing.T) {
	slept := fakeClock(t)
	wd := &waited{limit: &waitLimit{start: now(), timeout: time.Minute}}
	*slept = time.Minute - 1
	if err := wd.inTime(tracker.PR{Number: 9}); err != nil {
		t.Errorf("with time left: %v", err)
	}
	*slept = time.Minute
	if err := wd.inTime(tracker.PR{Number: 9}); err == nil {
		t.Error("nothing refused with no time left")
	}
}

// A push during the gates' own read leaves the approval stale and the checks
// unreported; the refusal names the push.
func TestWaitNamesThePushAheadOfWhatFollowsFromIt(t *testing.T) {
	for _, bothGone := range []bool{false, true} {
		fakeClock(t)
		f := runningFinish()
		f.onRead = func(n int) error {
			if n > 1 {
				setChecks(f, "green")
			}
			if n == 4 {
				f.pr.HeadSHA = "def"
				f.pr.ApprovedBy, f.pr.StaleApprovals = nil, []tracker.Approval{{Login: "myorg-reviewy[bot]", Commit: "abc"}}
				if bothGone {
					setChecks(f, "failed")
				}
			}
			return nil
		}
		_, err := finishWaiting(f, crewRoles, finishOptions{})
		wantRefused(t, f, err, "HEAD_MOVED")
	}
}

// A token that expires by the last look is named there as during the wait.
func TestWaitNamesARejectedTokenAtTheLastLook(t *testing.T) {
	fakeClock(t)
	f := runningFinish()
	f.onRead = func(n int) error {
		if n > 1 {
			setChecks(f, "green")
		}
		if n == 5 {
			f.prCommentsErr = errors.New("gh api: HTTP 401: Bad credentials")
		}
		return nil
	}
	_, err := finishWaiting(f, crewRoles, finishOptions{})
	wantRefused(t, f, err, "GH_UNREACHABLE")
	if !strings.Contains(err.Error(), "rejected the token after 1m") {
		t.Errorf("err = %v", err)
	}
}
