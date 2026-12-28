# M27: v2.2.0 ships protocol 2.2

Tracking issue: [#497](https://github.com/radiusred/gh-codecrew/issues/497) · Synthesized
2026-12-28 by the doc-synthesizer role
([radiusred-wordy](https://github.com/apps/radiusred-wordy)) from the milestone's own trail: #497,
its two tasks ([#498](https://github.com/radiusred/gh-codecrew/issues/498) and
[#501](https://github.com/radiusred/gh-codecrew/issues/501)), their pull requests
([#499](https://github.com/radiusred/gh-codecrew/pull/499) and
[#502](https://github.com/radiusred/gh-codecrew/pull/502)) and the housekeeping pull request
[#500](https://github.com/radiusred/gh-codecrew/pull/500). M27 adopts no capture.

Counts, taken from the API on 2026-12-28 at 02:13 UTC: three requirements, none added, struck or
amended (#497's body has no edits); two tasks; three merged pull requests with nine commits on them;
six reviews, of which three request changes and three approve; four comments on #497, all QA
verdicts; no `**Decision:**` or `**Gate resolved:**` comment and two `**Deviation:**` comments, one
on each task. Neither task was labelled `cc:needs-decision`.

## Goal and outcome

v2.2.0 releases what two earlier milestones had put on `main`. Their records say what was built and
why: [M25](25-review-loops-end-and-task-finish-waits-and-takes-partial-prs.md), bounded review
rounds, the implementer's self-check and a `task finish` that waits and takes partial pull
requests; and [M26](26-a-crews-apps-can-be-created-on-a-headless-machine.md), creating a crew's
Apps on a headless machine. Both records call their work unreleased, which was true when they were
written.

The operator asked for one release carrying both, before 8 January 2027, when a new crew's headless
machine is due. The merge base check captured in
[#489](https://github.com/radiusred/gh-codecrew/issues/489) was left out by the operator's ruling,
which is recorded in [#497](https://github.com/radiusred/gh-codecrew/issues/497)'s goal and nowhere
else on the trail. #489 is still open.

[v2.2.0](https://github.com/radiusred/gh-codecrew/releases/tag/v2.2.0) was published on 2026-12-28
at 01:50:59 UTC with all five assets. The
[release evidence](https://github.com/radiusred/gh-codecrew/issues/498#issuecomment-8136002607) on
#498 has the merge commit, the tag, the build and the upgrade of the operator's machine. It also
records the operator's approval of the tag; that approval appears on the trail only in the
implementer's words.

| Requirement | What it asks, in short | Final status | QA verdicts |
|---|---|---|---|
| M27-R1 | v2.2.0 is released with protocol 2.2, and a pointer naming an earlier minor keeps working | [satisfied](https://github.com/radiusred/gh-codecrew/issues/497#issuecomment-8136117184) | one |
| M27-R2 | whoever upgrades can tell what changed and what to do | [satisfied](https://github.com/radiusred/gh-codecrew/issues/497#issuecomment-8136400258) | two: "not satisfied", then "satisfied" |
| M27-R3 | the release table `roles sync` reads covers v2.2.0 | [satisfied](https://github.com/radiusred/gh-codecrew/issues/497#issuecomment-8136117891) | one |

## Decisions and their trade-offs

No Decision was posted in this milestone. The choices below come from the task plans, the pull
request descriptions and the Deviations.

**The release followed the shape of v2.1.0's.** [#498](https://github.com/radiusred/gh-codecrew/issues/498)
planned three parts: one pull request flipping the protocol version and the documents
([#499](https://github.com/radiusred/gh-codecrew/pull/499)), an annotated tag on its merge commit
once the operator agreed, and the regenerated release table afterwards as housekeeping
([#500](https://github.com/radiusred/gh-codecrew/pull/500)). The flip waited for the M25 and M26
records, because it rewrites the "not yet released" notes.

**An earlier minor is current, with no step for the user.** 2.2 is additive, so a pointer naming
2.0 or 2.1 is read as it stands. This hub's own pointer was still moved to 2.2 by hand. The cost,
stated in the plan and in #499, was that an agent dispatched here on v2.1.1 would stop at its
version check, so the upgrade had to follow the tag at once.

**The published tag was left alone.** When QA found wording wrong in the released documents,
[#501](https://github.com/radiusred/gh-codecrew/issues/501) planned a fix on `main` only. The
v2.2.0 tag keeps the README, introduction, changelog and SPEC text it was cut with, and the
corrections in [#502](https://github.com/radiusred/gh-codecrew/pull/502) are on `main`. The binary
did not change. The trail records no alternative that was weighed.

## Deviations

- The plan allowed one edit to the changelog entries it carried over. The entry on the credentials
  folder was also corrected, to say that Windows has no such file modes, because
  [M26's record review](https://github.com/radiusred/gh-codecrew/pull/496) had shown that the
  unqualified claim promised a Windows user privacy the verb does not give
  ([Deviation](https://github.com/radiusred/gh-codecrew/issues/498#issuecomment-8135762930)).
- #501's plan took SPEC §10's definition of "any verb" as complete and left it alone. The review of
  #502 showed that `identity new` with both `--owner` and `--no-route` loads no pointer, so SPEC
  changed after all
  ([Deviation](https://github.com/radiusred/gh-codecrew/issues/501#issuecomment-8136255549)).

## What review and QA changed

The reviews of the flip fixed upgrade instructions that failed on a hub with a forked file: a bare
`roles sync` refuses and writes nothing there. They also fixed a shell block that did not parse, a
selective sync that left an old `.codecrew/AGENTS.md` behind, the introduction's summary of what a
later review round covers, and a sample commit body in CLI.md
([first](https://github.com/radiusred/gh-codecrew/pull/499#issuecomment-8135763198) and
[second](https://github.com/radiusred/gh-codecrew/pull/499#issuecomment-8135878650) answers).

QA then ran the published binary and judged M27-R2
["not satisfied"](https://github.com/radiusred/gh-codecrew/issues/497#issuecomment-8136117593) for
two reasons. The README and introduction said an old `gh` is refused before any verb runs, though
some verbs do not check it. The changelog's upgrade step produced no commit on a detached `HEAD`,
and did not say to use a branch. #501 and #502 corrected both, and QA's
[later verdict](https://github.com/radiusred/gh-codecrew/issues/497#issuecomment-8136400258) is
"satisfied".

QA also reported gaps in test coverage, on
[#498](https://github.com/radiusred/gh-codecrew/issues/498#issuecomment-8136109106) and
[#501](https://github.com/radiusred/gh-codecrew/issues/501#issuecomment-8136395312). None of them
became a task:

- No release smoke check runs the published binary's lookup of an earlier-minor hub and spoke.
- The test that the release table covers every tag passes without the v2.2.0 rows as long as the
  texts still match the binary's own, which are exempt. QA matched the six rows to the tagged bytes
  by hand.
- No test covers the corrected exception list or the detached-`HEAD` recovery, so the checks that
  pass now would also pass with the wording that failed.

## The front door

The flip in #499 moved the README and the introduction to v2.2.0, and #502 corrected them. This
record's pull request changes neither; it adds the ROADMAP row.
