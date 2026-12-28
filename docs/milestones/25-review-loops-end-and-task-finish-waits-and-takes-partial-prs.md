# M25: Review loops end, guards are probed before review, and task finish waits and takes partial PRs

Tracking issue: [#454](https://github.com/radiusred/gh-codecrew/issues/454) · Synthesized 2026-12-28 by the doc-synthesizer role
([radiusred-wordy](https://github.com/apps/radiusred-wordy)) from the milestone's trail.

The counts below were taken from the GitHub API on 2026-12-28 at 01:13 UTC:

- **Fifteen** task sub-issues: [#455](https://github.com/radiusred/gh-codecrew/issues/455), [#458](https://github.com/radiusred/gh-codecrew/issues/458), [#460](https://github.com/radiusred/gh-codecrew/issues/460), [#462](https://github.com/radiusred/gh-codecrew/issues/462), [#464](https://github.com/radiusred/gh-codecrew/issues/464), [#465](https://github.com/radiusred/gh-codecrew/issues/465), [#467](https://github.com/radiusred/gh-codecrew/issues/467), [#468](https://github.com/radiusred/gh-codecrew/issues/468), [#471](https://github.com/radiusred/gh-codecrew/issues/471), [#473](https://github.com/radiusred/gh-codecrew/issues/473), [#476](https://github.com/radiusred/gh-codecrew/issues/476), [#479](https://github.com/radiusred/gh-codecrew/issues/479), [#481](https://github.com/radiusred/gh-codecrew/issues/481), [#483](https://github.com/radiusred/gh-codecrew/issues/483), [#490](https://github.com/radiusred/gh-codecrew/issues/490).
- **Fifteen** merged pull requests, one per task, holding **52** commits:
  [#456](https://github.com/radiusred/gh-codecrew/pull/456), [#459](https://github.com/radiusred/gh-codecrew/pull/459), [#461](https://github.com/radiusred/gh-codecrew/pull/461), [#463](https://github.com/radiusred/gh-codecrew/pull/463), [#466](https://github.com/radiusred/gh-codecrew/pull/466), [#469](https://github.com/radiusred/gh-codecrew/pull/469), [#470](https://github.com/radiusred/gh-codecrew/pull/470), [#472](https://github.com/radiusred/gh-codecrew/pull/472), [#474](https://github.com/radiusred/gh-codecrew/pull/474), [#475](https://github.com/radiusred/gh-codecrew/pull/475), [#477](https://github.com/radiusred/gh-codecrew/pull/477), [#480](https://github.com/radiusred/gh-codecrew/pull/480), [#482](https://github.com/radiusred/gh-codecrew/pull/482), [#484](https://github.com/radiusred/gh-codecrew/pull/484), [#491](https://github.com/radiusred/gh-codecrew/pull/491).
- **47** reviews on those pull requests: **32** requests for changes and **15** approvals.
- **14** Decision records (three on the milestone issue, eleven on tasks) and **eight** Deviation
  records (all on tasks). There is no `**Gate resolved:**` record, and no task was labelled
  `cc:needs-decision`.

One further pull request, [#457](https://github.com/radiusred/gh-codecrew/pull/457), was closed unmerged and is covered under
[What else moved](#what-else-moved). M26 ([#486](https://github.com/radiusred/gh-codecrew/issues/486)) ran beside this milestone and gets its own
record.

**M25 is merged but not released.** v2.1.1 is still the latest release. Everything here is on
`main` as protocol 2.2 work, the protocol version stays at 2.1 until the release, and the operator
wants 2.2.0 before 8 January
([Decision](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8134831943)).

## Goal and outcome

The milestone holds the first contract changes for protocol 2.2, from the feedback of a large
project running CodeCrew. A pull request there reached a fifth review round. Every finding was
fair, but nothing said what a later round covers, and nothing asked the implementer to try the
change's own guards first. The same feedback found that `task finish` could not wait for running
checks and had no gated finish for a pull request that is only part of a task. Planning that work
then showed that the verb checked neither the commit an approval was given on nor the pull
request's base branch.

It opened with two requirements. R3 and R4 were added the same day after the operator asked whether
their captures were not part of the same milestone, and R5 three minutes later
([R3 and R4](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8121448430), [R5](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8121499361)). The rejected alternatives were a
second milestone, which would split one round of feedback across two records, and fixing R5 inside
the new `--wait` option, which would have hidden a change to every finish. The Gates section was left
as the scaffold's placeholder.

| Requirement | Subject | Final status (QA) | Verdicts |
| --- | --- | --- | --- |
| M25-R1 | a review loop ends | [satisfied](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8135169357) | nine: eight "not satisfied", then "satisfied" |
| M25-R2 | the implementer checks its own work before review | [satisfied](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8121389519) | two |
| M25-R3 | `task finish` can wait for running checks | [satisfied](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8124115434) | two |
| M25-R4 | a partial pull request has a gated finish | [satisfied](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8124115906) | two |
| M25-R5 | approval on the current head, base is the default branch | [satisfied](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8124116517) | two |

The later verdict stands in every row. R2 to R5 each took one remedy. For R2 it was SPEC text:
SPEC omitted the short report and the reviewer's duty to test it ([#460](https://github.com/radiusred/gh-codecrew/issues/460)). For R3, R4 and R5 it
was one task, [#479](https://github.com/radiusred/gh-codecrew/issues/479): the wait did not see a comment-only review, a `Part of` reference in the
middle of a line could pass, and a plain finish ignored an approval gone stale by its last read.
R1's history is below.

The captures [#450](https://github.com/radiusred/gh-codecrew/issues/450), [#451](https://github.com/radiusred/gh-codecrew/issues/451), [#452](https://github.com/radiusred/gh-codecrew/issues/452) and [#453](https://github.com/radiusred/gh-codecrew/issues/453) were adopted and closed by `task finish`.

## The decisions that shaped it

### A later round is bounded, with two exceptions

The reviewer's first round covers the whole pull request and reports everything at once. A later
round may request changes for an earlier blocking finding still open, a defect in what was pushed
since, a refusal the contract makes mandatory, or a serious defect an earlier round missed
([Decision](https://github.com/radiusred/gh-codecrew/issues/455#issuecomment-8120806667)). The trade-off is that a later round can still find something new,
if it is serious and the review says it was missed. The rejected alternative was the narrower limit
of the first two only, as [#450](https://github.com/radiusred/gh-codecrew/issues/450) proposed. It would have told a reviewer to approve a pull request
the housekeeping test says to refuse, and to stay quiet about a security hole.

### The self-check is a principle, not a checklist

Before opening a pull request and before pushing a fix, the implementer runs what CI runs, probes
the guards the change could affect, and reports the result in the pull request body, in one line if
no guard is affected. The reviewer treats that report as a claim to test
([Decision](https://github.com/radiusred/gh-codecrew/issues/455#issuecomment-8120806987)). A principle needs judgment that a list would not. A longer list
in the shipped contract was rejected because it costs the same on a small change. Project lists
belong in `implementer.local.md`.

### Why M25-R1 took nine verdicts

R1 asks for text in the contracts and SPEC, so the Go suite cannot judge whether the rules agree.
The plan of [#460](https://github.com/radiusred/gh-codecrew/issues/460) recorded that a test pinning prose would not prove agreement, and left the
check to walkthroughs. QA replayed real and local timelines against the merged contracts and
eight times found a case the rules did not cover. Each of the first seven got its own remedy task.

| Verdict on R1 | What QA found | Remedy |
| --- | --- | --- |
| [1](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8121191637) | an answer with no push had no route back to the reviewer; SPEC left out two rules | [#460](https://github.com/radiusred/gh-codecrew/issues/460) |
| [2](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8121389018) | the rule against a second dispatch stopped the round an operator reopens | [#462](https://github.com/radiusred/gh-codecrew/issues/462) |
| [3](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8121869813) | a fresh reviewer's reading list missed the answer or request that called for the round | [#468](https://github.com/radiusred/gh-codecrew/issues/468) |
| [4](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8122137539) | a comment-only review counted as a round, so the first full round could be skipped | [#471](https://github.com/radiusred/gh-codecrew/issues/471) |
| [5](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8122549493) | a fix and a full review could be dispatched together | [#473](https://github.com/radiusred/gh-codecrew/issues/473) |
| [6](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8122814711) | a manual dismissal and a queued push could both send the reviewer to one head | [#476](https://github.com/radiusred/gh-codecrew/issues/476) |
| [7](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8123319752) | a changed base could widen the diff under an approval on the same head | [#481](https://github.com/radiusred/gh-codecrew/issues/481) |
| [8](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8123871518) | the merge base can move while the base branch keeps its name | scoped out, [#489](https://github.com/radiusred/gh-codecrew/issues/489) |

The decisions those remedies left in place:

- **An answer without a push is a hand-back to the coordinator**
  ([Decision](https://github.com/radiusred/gh-codecrew/issues/460#issuecomment-8121225784)). Asking the author to push an empty commit was rejected, since it
  dismisses reviews and records nothing.
- **A judged head goes back only when something since calls for another round**
  ([Decision](https://github.com/radiusred/gh-codecrew/issues/462#issuecomment-8121421356)). Adding the operator's case as one more exception was rejected,
  because the next case would have been waiting.
- **"Reopening a PR" is defined once, in SPEC §7**, and the contracts point to it
  ([Decision](https://github.com/radiusred/gh-codecrew/issues/462#issuecomment-8121543393)). A seat has to follow a link, but the wordings in four contracts
  had already come apart.
- **The author answers every changes request with a push or a reply, and the fix goes first.**
  Whatever else calls for a round waits for it. The reason recorded in the plan of [#473](https://github.com/radiusred/gh-codecrew/issues/473) is that
  the implementer's webhook receiver acts on a changes request at once and reads no comments.
- **The reviewer's seat has one session on a pull request at a time**, posts its verdict on the
  commit it read, and names the merge base it read it against. These came through the Deviations on
  [#476](https://github.com/radiusred/gh-codecrew/issues/476) and [#481](https://github.com/radiusred/gh-codecrew/issues/481) listed below.

**The scope decision.** After the eighth verdict the operator decided that R1 covers what each round
looks at, and not what happens when a branch, merge base or event moves between a review and the
merge ([Decision](https://github.com/radiusred/gh-codecrew/issues/454#issuecomment-8134831943)). The rejected alternative was to keep fixing each timing case
as QA found it. The trade-off is that one open finding ships unfixed. [#490](https://github.com/radiusred/gh-codecrew/issues/490) made SPEC §7 say what
the contracts already did: the merge base is compared only once a pull request has been given
another base branch, and a base branch moved onto commits the pull request already contains is not
looked for. The check that would catch every moved merge base is captured in [#489](https://github.com/radiusred/gh-codecrew/issues/489). The earlier
timing fixes stay. QA's ninth verdict judged R1 "satisfied" under that scope.

### `task finish` holds the approval to the head

An approval on an earlier commit now refuses `APPROVAL_STALE`, and a base other than the default
branch refuses `WRONG_BASE` ([Decision](https://github.com/radiusred/gh-codecrew/issues/465#issuecomment-8121549877)). The head is compared exactly, so a
clean rebase costs another review round, even where GitHub's own rules would let the approval
stand. Comparing the diffs was rejected as a judgment a gate should not make, and nobody asked for
an option to accept an older approval. The implementing seat had reproduced both merges against a
stubbed GitHub before the change.

### `task finish --wait`

The wait asks every other gate first, stops at the first failed check or a moved head
(`HEAD_MOVED`), reads all the gates again when checks turn green, and never rebases or pushes.
Three records set its limits:

- **Timing** ([Decision](https://github.com/radiusred/gh-codecrew/issues/464#issuecomment-8121631922)). The default limit is 50 minutes, under the one-hour
  life of an App token. Green must be read twice, 30 seconds apart, because a job that needs another
  registers only when that one ends. Minting a new token inside the verb was rejected, since a merge
  should run under its caller's credentials.
- **A person's comment stops it** (`PR_COMMENTED`, [Decision](https://github.com/radiusred/gh-codecrew/issues/464#issuecomment-8121856032)). A harmless
  comment stops the merge too. Recognising an operator's request by its words was rejected, and so
  was counting Apps' comments, which arrive just as checks end.
- **One last read before the merge** ([Decision](https://github.com/radiusred/gh-codecrew/issues/464#issuecomment-8122379998)). GitHub pins a merge to the
  head commit only, so a change in the moment after that read is still missed, and `CLI.md` says so.
  That Decision rejected the same read for a finish without `--wait`.

That last rejection did not stand. QA found that a plain finish could merge on an approval that had
gone stale by its final read
([finding](https://github.com/radiusred/gh-codecrew/issues/465#issuecomment-8123149998)), and the plan of [#479](https://github.com/radiusred/gh-codecrew/issues/479) gave both kinds of finish one shared
last check. The reversal is recorded in that plan and [#480](https://github.com/radiusred/gh-codecrew/pull/480), not in a Decision comment. The same
task widened the wait to everything a person writes: conversation comments, submitted reviews and
inline threads, edits included.

### Partial pull requests

`task finish <n> --piece <pr>` runs a partial pull request through the same gates, merges it,
records it on the task and leaves the task open ([Decision](https://github.com/radiusred/gh-codecrew/issues/467#issuecomment-8121891752)). The caller names
the pull request, which must open a line with `Part of #<n>` and close nothing. Finding parts by a
mention was rejected as prose that two open parts make ambiguous, and a separate verb because two
sets of gates would have to be kept the same. The trade-offs are that `status` does not show an open
partial pull request as in review, and no gate checks that every planned part has merged before the
last one.

The `Part of` line is read from GitHub's rendering of the body, and only a plain-text `Part of `
followed by a link to the issue counts. Bold text and `Part of:`, which passed before, now refuse.
When the reviewer asked for the older forms to be read for already-merged parts, the implementer
[answered with no code change](https://github.com/radiusred/gh-codecrew/pull/480#issuecomment-8123925273): no release had carried the
looser rule, and the repository held no merge record. The reviewer approved the same head.

## Deviations

- [#462](https://github.com/radiusred/gh-codecrew/issues/462): the change also edited the implementer, reviewer and doc-synthesizer contracts and
  `docs/identities.md`, because the coordinator alone cannot hold a merge already dispatched
  ([record](https://github.com/radiusred/gh-codecrew/issues/462#issuecomment-8121483366)).
- [#467](https://github.com/radiusred/gh-codecrew/issues/467): `milestone close` also gathers decisions from partial pull requests; the closing refusal
  became `PIECE_CLOSES_ISSUE` and covers any issue; `PIECE_TOO_LONG` was added for more commits than
  GitHub lists; SPEC §7 was not edited ([record](https://github.com/radiusred/gh-codecrew/issues/467#issuecomment-8122824255)).
- [#473](https://github.com/radiusred/gh-codecrew/issues/473): the author's duty to answer every changes request had to be in the authors' own
  contracts, so more files changed than planned ([record](https://github.com/radiusred/gh-codecrew/issues/473#issuecomment-8122678866)).
- [#476](https://github.com/radiusred/gh-codecrew/issues/476): three records. One session per pull request replaced a second read before posting, which
  two sessions could both pass ([record](https://github.com/radiusred/gh-codecrew/issues/476#issuecomment-8122912502)). The verdict now names its commit, since
  `gh pr review` lands on whatever the head is at posting time ([record](https://github.com/radiusred/gh-codecrew/issues/476#issuecomment-8123001825)). The
  reviewer reads the diff from that commit, and a housekeeping merge names it
  ([record](https://github.com/radiusred/gh-codecrew/issues/476#issuecomment-8123067681)).
- [#479](https://github.com/radiusred/gh-codecrew/issues/479): the pull request body is read as GitHub renders it instead of by a line scanner, which
  would have needed more of a Markdown parser with each case ([record](https://github.com/radiusred/gh-codecrew/issues/479#issuecomment-8123470880)).
- [#481](https://github.com/radiusred/gh-codecrew/issues/481): the verdict names the merge base instead of the base branch, because a branch can move
  under the same name ([record](https://github.com/radiusred/gh-codecrew/issues/481#issuecomment-8123496251)).

## What else moved

- **The seats' models.** The operator named new model versions on 2026-12-27. The first attempt,
  [#457](https://github.com/radiusred/gh-codecrew/pull/457), took the housekeeping path and was sent back: an operator's choice is a decision and needs
  a task. It became [#458](https://github.com/radiusred/gh-codecrew/issues/458), which carries no requirement
  ([Decision](https://github.com/radiusred/gh-codecrew/issues/458#issuecomment-8121007622)).
- **A task opened under the wrong author.** [#471](https://github.com/radiusred/gh-codecrew/issues/471) shows the operator as its author because a token
  mint failed and `gh` fell back to the operator's sign-in. The coordinator
  [corrected the record](https://github.com/radiusred/gh-codecrew/issues/471#issuecomment-8122171327): nothing in it is the operator's word.
- **Tests only.** [#483](https://github.com/radiusred/gh-codecrew/issues/483) added the two regression tests QA found missing for R3 and R4.
- **Captured along the way:** [#478](https://github.com/radiusred/gh-codecrew/issues/478) (a stray argument silently drops the flags after it in other
  verbs) and [#489](https://github.com/radiusred/gh-codecrew/issues/489) (the moved merge base). Both are open.

## What a reader should know

- Until 2.2 is released, the installed v2.1.1 treats the changed contracts on `main` as forked text
  and `roles sync` refuses to overwrite them, as [#456](https://github.com/radiusred/gh-codecrew/pull/456) and QA recorded.
- The wait and the partial finish were tested against stubbed GitHub replies and local fixtures.
  [#470](https://github.com/radiusred/gh-codecrew/pull/470) and [#475](https://github.com/radiusred/gh-codecrew/pull/475) record that no live wait and no live partial merge had been run.
- The operator's requests of 2026-12-27, for bounded rounds, the self-check and several pull requests
  per task, are on the trail through the coordinator's and implementer's records, not in comments by
  the operator. The scope decision on R1 was likewise posted by the coordinator seat.
