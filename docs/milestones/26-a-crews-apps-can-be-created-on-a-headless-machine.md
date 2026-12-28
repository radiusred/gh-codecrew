# M26: A crew's Apps can be created on a headless machine

Tracking issue: [#486](https://github.com/radiusred/gh-codecrew/issues/486) ·
Synthesized 2026-12-28 by the doc-synthesizer role
([radiusred-wordy](https://github.com/apps/radiusred-wordy)) from the milestone's own trail: #486,
its two tasks ([#487](https://github.com/radiusred/gh-codecrew/issues/487), and
[#493](https://github.com/radiusred/gh-codecrew/issues/493), the follow-up to QA's verdict), their
pull requests ([#488](https://github.com/radiusred/gh-codecrew/pull/488),
[#494](https://github.com/radiusred/gh-codecrew/pull/494)) and the capture #487 adopts
([#485](https://github.com/radiusred/gh-codecrew/issues/485)).

Counts, taken from the API on 2026-12-28 at 01:17 UTC: three requirements, none added, struck or
amended (#486's body has no edits); two tasks, two merged pull requests and five commits on them;
five reviews, of which three request changes and two approve; two comments on #486, both QA
verdicts; no `**Decision:**`, `**Deviation:**` or `**Gate resolved:**` comment on the milestone,
its tasks or their pull requests. The decisions below come from the milestone and task plans, the
pull request descriptions, the reviews and the answers to them.

## Goal and outcome

The operator asked for the capture [#485](https://github.com/radiusred/gh-codecrew/issues/485) on
2026-12-27: a crew on another project was to be set up on a new machine with no browser, running
`identity new` over ssh so that each App's private key is written where it is used and never
copied. That took a forward to a new random port for every App, a personal token made only to
create the first one, and a credentials folder that other users of the machine could read. The
machine is due after 8 January 2027, and [#486](https://github.com/radiusred/gh-codecrew/issues/486)
leaves the release that carries the change to the operator to schedule.

All three requirements are satisfied and merged to `main`. **None of it is in a release yet:** the
latest release is v2.1.1, which does not have it. The release is now its own
milestone, M27 ([#497](https://github.com/radiusred/gh-codecrew/issues/497)), opened the same day this
record was written, to ship M25 and M26 together as v2.2.0; it was still open when this was checked,
at 01:23 UTC.

| Requirement | What it asks, in short | Final status | QA verdicts |
|---|---|---|---|
| M26-R1 | `identity new` can listen on a named port on 127.0.0.1, and the page accepts only the answer to its own request | [satisfied](https://github.com/radiusred/gh-codecrew/issues/486#issuecomment-8135256731) | two: "not satisfied", then "satisfied" |
| M26-R2 | no GitHub sign-in or token when the owner is named and no routing is asked for | [satisfied](https://github.com/radiusred/gh-codecrew/issues/486#issuecomment-8135022933) | one |
| M26-R3 | what it stores is private to its user whatever the umask | [satisfied](https://github.com/radiusred/gh-codecrew/issues/486#issuecomment-8135022933) | one |

## What was built

[CLI.md](../../CLI.md#gh-codecrew-identity-new) has the reference, and
[identities.md](../identities.md#creating-the-apps-on-a-headless-machine) the recipe: one ssh
forward, then one `identity new ... --owner ... --no-route --port N` per role.

- `--port N` serves the local page on `127.0.0.1:N`, so one forward serves every App. Without it the
  port is random, as before.
- With `--owner` and `--no-route` both given, the machine needs no GitHub sign-in or token. The
  browser still has to be signed in to GitHub.
- On Unix, the credentials folder is `0700` and the key and stub are `0600`, whatever the umask.
  Windows has no such modes: none is set there, and nothing checks who else can read the folder.

## Decisions and their trade-offs

**A guarded page, because a named port can be guessed.** The task plan
([#487](https://github.com/radiusred/gh-codecrew/issues/487)) added the manifest flow's `state`
value, so that `/callback` takes a code only with the random value this run sent to GitHub. The
first review found that this was not enough: any local user who could load the form could read the
state. The page is now also served only at a whole address that ends in a random value, and only for
the loopback host it listens on. The cost is that the operator must open the address exactly as
printed.

**Direct HTTPS for the two tokenless calls.** `gh` refuses to make a call without a token, so the
owner look-up and the manifest exchange go to `https://api.github.com` directly, with no GitHub
credentials, even where `GH_TOKEN` is set
([#488](https://github.com/radiusred/gh-codecrew/pull/488)). The optional webhook secret update is
signed with the new App's own key. Without both `--owner` and `--no-route`, the look-up and the
exchange still go through `gh`. With both, no hub is read, so the App's homepage is the owner's
page, and routing is left for the caller to write.

**The folder is checked before an App exists.** On every platform the verb makes the folder and
creates and removes a file in it before the browser step, and refuses if it cannot. On Unix it
also refuses a folder that belongs to another user or cannot be made `0700`. On Windows the owner
and permission checks are skipped. Each file is written fresh and renamed over any old one, so a
descriptor already open on an old key never sees the new one.

**An existing wider folder is narrowed, not refused** (on Unix). The catch, recorded on
[#488](https://github.com/radiusred/gh-codecrew/pull/488): an agent that reads a key from that folder
as a different user loses access. The output, the changelog and the identities page say so.

**One rule for `--port` spellings.** Only plain digits from 1 to 65535 are taken, with no leading
zero, sign, prefix or separator, and every `--port` given is checked, not only the last.
[#494](https://github.com/radiusred/gh-codecrew/pull/494) records that `08765` is refused although
its meaning is clear, so that one rule covers every leading zero.

**Repository pre-selection was left out.** Point 4 of #485 suggested an `--install-on` option.
GitHub's documented link takes numeric repository IDs, and reading a private repository's ID needs a
token, which this form does without. It is now the capture
[#492](https://github.com/radiusred/gh-codecrew/issues/492).

## What review and QA changed

**Review of [#488](https://github.com/radiusred/gh-codecrew/pull/488)**, three rounds. The
[first](https://github.com/radiusred/gh-codecrew/pull/488#pullrequestreview-6523849437) found four
blocking problems: a restrictive umask broke first-time set-up; rewriting a key in place could show
the new key to someone holding the old file open; the page handed its state to anyone who loaded it;
and no real tokenless exchange was on record. The
[second](https://github.com/radiusred/gh-codecrew/pull/488#pullrequestreview-6524799886) found a case
the first had missed: a `0700` folder owned by another user passed the check, so GitHub would have
created the App before the key write failed. The
[third](https://github.com/radiusred/gh-codecrew/pull/488#pullrequestreview-6524824077) approved.

**The live exchange** could not be proved by tests. The operator ran a build of the branch with an
empty home and no token in the environment, and reported that the App was created. The implementer
[then checked](https://github.com/radiusred/gh-codecrew/pull/488#issuecomment-8134781047) the file
modes and signed `GET /app` with the saved key, and recorded the limit of that: "I did not watch the
run itself; that it had no credentials rests on the command above." The reviewer and QA accepted
this as the evidence.

**QA's [first pass](https://github.com/radiusred/gh-codecrew/issues/486#issuecomment-8135022933)**
found M26-R1 "not satisfied". `--port 065536` opened port 27486, and `--port 010000` used 4096,
because Go's integer flag reads a leading zero as octal. The shipped tests had no such spelling.
[#493](https://github.com/radiusred/gh-codecrew/issues/493) was opened as the remedy, and also added
the tests QA had [found missing](https://github.com/radiusred/gh-codecrew/issues/487#issuecomment-8135018024)
for M26-R2 and M26-R3. Its
[review](https://github.com/radiusred/gh-codecrew/pull/494#pullrequestreview-6524869536) found that a
bad `--port` followed by a good one still got through. After that fix,
[the second verdict](https://github.com/radiusred/gh-codecrew/issues/486#issuecomment-8135256731)
on M26-R1 was "satisfied".

**One gap in the tests remains.** QA
[noted](https://github.com/radiusred/gh-codecrew/issues/487#issuecomment-8135251181), after #494 had
merged, that no shipped test reuses a fixed port across runs or checks that runs without `--port`
get their own loopback ports. QA checked both by hand on the built command and found the behaviour
correct.
