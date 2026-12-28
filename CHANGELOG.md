# Changelog

All notable changes to CodeCrew. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); the CLI follows
semantic versioning, and the protocol carries its own version (SPEC §5).

## [Unreleased]

Nothing yet.

## [2.2.0] — 2026-12-28

The second protocol minor. 2.2 is additive: every pointer, layout and recorded
comment 2.0 and 2.1 accepted stays valid, a pointer naming either is current
with nothing to migrate, and seven refusal codes are added with none
repurposed. The reviewer contract now says what each review round covers, so
that a review loop ends, and the implementer contract asks for a self-check
before each review. `task finish --wait` waits for running checks and
`task finish --piece` merges a pull request that is only part of its task.
`identity new --port`, and `identity new` with `--owner` and `--no-route`, let
a crew's Apps be created on a machine with no browser and no GitHub sign-in.

**What refuses or changes where it did not before.** `task finish` refuses an
approval given on an earlier commit than the pull request's head
(`APPROVAL_STALE`), a pull request into another branch than the default one
(`WRONG_BASE`), and an argument it does not know. `identity new` narrows a
`~/.config/codecrew/` that other users can enter to `0700`, except on Windows,
so an agent that reads a key there as a different user loses access.

**What an operator does.**

1. Upgrade every seat's binary, on every machine and orchestrator that runs
   the verbs, before running `roles sync` anywhere: the new contracts name
   options an older binary does not have.

   ```sh
   gh extension upgrade codecrew
   ```

2. Run `gh codecrew status` in each repository. For each contract and for
   `.codecrew/AGENTS.md` it says nothing when the file is current, and
   otherwise whether it is missing, an earlier release's text, or the
   project's own, which is a fork.

3. Bring the missing and earlier ones up to date, with a branch checked out: on
   a detached `HEAD`, `roles sync` writes the files and prints the commit to
   make by hand. When `status` names no fork:

   ```sh
   gh codecrew roles sync
   ```

   When it names one, that command refuses and writes nothing. Name every file
   that is not a fork instead, `.codecrew/AGENTS.md` included if `status`
   says it is missing or an earlier release's. With a forked coordinator
   contract, for example:

   ```sh
   gh codecrew roles sync implementer reviewer qa doc-synthesizer .codecrew/AGENTS.md
   ```

   Deliver the commit as a housekeeping pull request.

4. See what to bring over to a fork by hand:

   ```sh
   gh codecrew roles diff coordinator
   gh codecrew roles diff .codecrew/AGENTS.md
   ```

`.codecrew/AGENTS.md` has not changed since 2.1.1, and the pointer's
`codecrew:` field needs no change.

### Review loops end, and the implementer probes guards before review

- The reviewer contract said nothing about the second round onwards, so each
  re-review was free to look at new ground and no round was ever the last. A
  "Rounds" section now has the first round cover the whole pull request and
  report everything at once, each finding marked blocking or non-blocking. A
  later round requests changes only for an earlier blocking finding still
  open, a defect in what was pushed since, a refusal the contract makes
  mandatory, or a serious defect an earlier round missed; anything else is a
  non-blocking note. A reviewer reads its seat's earlier reviews first,
  and the pull request's comments and inline threads since (#468). Only its
  seat's approval or changes request makes an earlier round, not a
  comment-only review; an approval dismissed by hand sends the reviewer back,
  who reads the reason given for it (#471). Every changes request
  gets a push or an answer from the author, a dismissed one included, and
  whatever else calls for a review waits for it, so a review never runs beside
  a fix (#473). The reviewer's seat has one session on a pull request at a
  time, and one sent twice for the same round posts one verdict. That verdict
  is posted on the commit the reviewer read, so a push that lands during a
  review is never approved unread, and the author of a housekeeping pull
  request merges only the commit that was approved (#476). The
  verdict names the merge base too, and a base branch changed since calls for
  a review of what that added (#481). On a pull request
  that was never given another base branch, a merge base that moves is not
  looked for, and SPEC §7 says so (#490).
  The coordinator contract says a dispatch brief does not widen a later round:
  only the operator reopens the whole pull request, in a comment on it (#450).
  It also sends the reviewer back when the findings are answered with no
  push, which it used to leave out (#460), and when the operator reopens a
  pull request the reviewer has already approved. SPEC §7 gains "Reopening a
  PR": which review meets that request in each tier, and which approval can
  merge afterwards; the seat that merges looks for the comment first (#462).
- The implementer contract asks for a self-check before opening the pull
  request and before pushing a fix: run what CI runs, and probe the guards
  the change could affect, not only the ones it edits. The pull request body
  says what was probed and what happened, in one line when no guard is
  affected, and the reviewer contract treats that as a claim to test (#451).
- SPEC §4, §7 and §8 and `docs/identities.md` say the same. This is contract
  and SPEC text: no verb, flag or refusal code changes with it. (#455, #460,
  #462, #468, #471, #473, #476, #481)

### `task finish` holds the approval to the head, and the base to the default branch

- An approval stands for the commit it was given on, and `task finish` did
  not read which one that was: with an approval on an older commit and green
  checks on a newer head, it merged commits nobody had reviewed, unless a
  GitHub rule had dismissed the approval first. It now refuses
  `APPROVAL_STALE` and names both commits. `--operator-confirm` in the solo
  tier still answers for the current head without an approval on it. A head
  rewritten by a rebase needs its approval again.
- It did not read the pull request's base either, so one into another branch
  passed every gate. It now refuses `WRONG_BASE` unless the base is the
  repository's default branch.
- Just before the merge it reads again what GitHub does not hold the merge
  request to: the task's state and label, and the pull request's state, head,
  base, checks, approvals and review decision. The base must still be the one
  the gates read (#479).
- `--dry-run` shows both as gates of their own. SPEC §8 and §10 carry the
  rules and the two codes. (#465)

### `task finish` can wait for running checks

- With slow CI, someone had to watch the checks and then call `task finish`,
  so every merge needed a babysitter. `task finish --wait` waits for checks
  that are still running and merges when they pass, for up to `--timeout`
  (50 minutes by default). It asks every other gate before it starts, stops
  as soon as one check fails, refuses the new code `HEAD_MOVED` when the head
  changes, refuses `PR_COMMENTED` when a person writes on the pull request
  meanwhile, in a comment, a review or an inline thread (#479), and reads every gate again before the merge. It never rebases or
  pushes (#453).
- Without `--wait` checks that still run refuse as before. `--wait --dry-run` waits for nothing and
  shows the checks gate as one the verb would wait for.
- The implementer and coordinator contracts name `--wait` for an approved
  pull request whose checks still run, in place of a dispatch or a poll per
  try. (#464)

### A task can be delivered as several pull requests

- `task finish` found the pull request that closes the task and merged only
  that one, so a task delivered in parts had its earlier parts merged by
  hand, past the gates. `task finish <n> --piece <pr>` puts a partial pull
  request through the same gates and merges it. The task stays open, keeps
  its adopted captures, and gets one comment naming the part and its merge
  commit. The verb refuses the new code `PIECE_UNLINKED` for a pull request
  whose body does not open a line with `Part of #<n>`, and
  `PIECE_CLOSES_ISSUE` for one that would close the task or any other issue,
  and `PIECE_TOO_LONG` for one with more commits than GitHub lists (#452).
- `task finish` ignored an argument after the task and every option behind
  it. It is an error now, so a `--piece` there cannot be lost and the whole
  task finished (#467).
- `milestone close` gathers the decisions recorded on partial pull requests
  with the rest, from the comment each merge left on the task, once GitHub
  confirms the pull request merged and is part of it.
- `--dry-run` said it would delete the head branch of a pull request from a
  fork, which `task finish` leaves alone. Both now say that it stays (#479).
- SPEC §4 says how such a task is planned and which pull request closes it,
  and the implementer, reviewer, coordinator and doc-synthesizer contracts say
  what each does with a part. A task with one pull request is finished as
  before. (#467)

### A crew's Apps can be created on a headless machine

- `identity new --port N` serves its local page on that port of `127.0.0.1`,
  so one ssh forward serves every App created on a machine with no browser. A
  port that is out of range or in use refuses at once; without the option the
  port is random, as before. Because a named port can be guessed and
  every user of the machine can reach it, the page is now served only at the
  whole address printed, which ends in a random value, and takes GitHub's
  answer only with the random `state` value the run sent. (#487)
- With `--owner` and `--no-route` both given, the machine `identity new`
  runs on needs no GitHub sign-in or token, so a new one can create its first App. It reads no
  pointer then, and the App's homepage is the owner's page instead of the
  hub's. (#487)
- The credentials folder is made `0700` and the stub `0600`, as the key
  already was, whatever the umask. **A folder that exists and is open to other
  users is narrowed** the next time `identity new` runs, and the output says
  so. An agent that reads a key from it as a different user loses access. A
  folder that cannot be made private, belongs to another user or takes no new
  file refuses before the App is created. Windows has no such modes: there the
  verb only checks that the folder takes a new file. (#487)

## [2.1.1] — 2026-10-10

The first patch under protocol 2.1, carrying what the fleet's first
fortnight on it surfaced. `task finish` asks GitHub's merge endpoint to
merge, so a ruleset bypass the caller holds is honoured instead of refused
client-side, and it and `task start` note a check a ruleset requires that
nothing reports (#392). After the merge it reads the task, and each capture
`--adopts` closes, back from GitHub and notes one still open, instead of
asserting that it closes (#386). `milestone evidence` resolves a private
repository's Actions, repository and other github.com links through the API
instead of refusing them `EVIDENCE_UNREACHABLE` (#388). `init`, `migrate`
and `roles sync` write the commit body SPEC §4 asks of a housekeeping
change (#389). A new repository learns before its first task that
`task finish` needs a reporting check: `init`'s `next:` lines say so, and
`task new` and `task start` note a repository with no workflow on
`pull_request` (#391). The reviewer contract says what the evidence of
`task start` is when an App holds the task, and the implementer contract
asks the PR body to link that start record (#390). The release workflows run
on a pinned `ubuntu-24.04` image before `ubuntu-latest` moves on 2026-10-19
(#380). No verb, flag or refusal code is added, removed or repurposed, and
the protocol stays at 2.1. What an operator does: upgrade every seat's
binary — every machine and orchestrator that runs the verbs — with
`gh extension upgrade codecrew`. A hub that wants #399's contract
clarifications runs `gh codecrew roles sync` and delivers its commit as a
housekeeping pull request, at its own pace.

### `task finish` reads the task back after the merge instead of asserting it closed

- `task finish` printed `merged PR #N; <task> closes via its closing
  keyword` and moved on, trusting GitHub to act on the keyword. On
  davison/md-notes#231 it did not, and the task stayed open until someone
  read its state. The merge line is now `merged PR #N`, and the verb reads
  the task back — up to four reads two seconds apart, since GitHub closes
  asynchronously — printing `<task> closed`, or `note: <task> is still open
  after the merge: GitHub did not act on the closing reference; close it by
  hand with a comment naming PR #N and <merge sha>`. Each capture closed by
  `--adopts` is read back the same way and reported closed only once it
  reads so, with the same `note:` when it does not. A still-open issue is a
  note, not a refusal: the exit status is unchanged, and so is the dry
  run's `would merge` line. The verb does not close the task itself; that
  needs SPEC text and is a protocol 2.2 capture (#407) (#400).

### Milestone evidence resolves a private repository's Actions and repository links

- `gh codecrew milestone evidence` resolved issue, pull request, commit and
  blob links through the API and fetched every other github.com link
  anonymously, which a private repository answers with 404: an Actions job
  URL and a bare repository link refused a private hub's record
  `EVIDENCE_UNREACHABLE` while `gh api` reached both. Every github.com shape
  the fleet cites now resolves through the API under the caller's auth, from
  one table in the venue: the repository root, Actions runs, attempts, jobs
  (`actions/runs/{run}/job/{job}`, with `?pr=` and step anchors) and
  workflows, commits and branches, `blob`/`tree` at a ref, compare,
  releases by tag, milestones, and issue comments, pull request reviews and
  review comments by their anchors — a comment anchor now resolves the
  comment itself, not just its issue.
- A github.com link of any other shape, under a private repository the API
  reads, cannot be verified either way, and prints
  `warning: github.com link cannot be verified` naming the path shape
  instead of refusing: a refusal means the evidence is dead, and this
  evidence is unverifiable. In a public repository such a link is fetched as
  before and a 404 still refuses; links to other hosts are unchanged.
  CLI.md's `milestone evidence` entry lists the table, and the qa
  contract says a `warning:` names either kind of unverified link. (#396)

### A new repository learns before its first task that `task finish` needs a reporting check

- A hub scaffolded by `init` has no workflow, and nothing said so until its
  first task — chartered, implemented, reviewed and approved — met
  `refused[NO_CHECKS]` at `task finish --dry-run`; the fix landed in a second
  task, after which the first was rebased and its approval dismissed
  (radiusred/trading-hub#4). `init`'s `next:` lines, hub and spoke mode
  alike, now say that `task finish` requires at least one check reporting on
  every pull request and refuses `NO_CHECKS` without one (SPEC §8), and that
  a repository without a workflow on `pull_request` adds one before its
  first task.
- `task new` and `task start` print one `note:` when the task's repository
  has no workflow triggered on `pull_request` — none at all, or none whose
  `on:` names it as an event, in a list or as a map key
  (`pull_request_target` does not count, nor a disabled workflow):
  `task finish` will refuse `NO_CHECKS` until a check reports on the task's
  pull request, so add a workflow that runs on `pull_request` and let it
  report.
  The read is the Actions workflow listing and each active workflow file on
  the default branch; any read that fails says nothing. A note, not a
  refusal — no exit status changes.
- `CLI.md`'s `init` and `task finish` entries cross-reference `NO_CHECKS`,
  and the `task new` and `task start` entries list the new read and the
  note. `init` scaffolding an always-reporting workflow is deferred to
  protocol 2.2 (#409). (#398)

### `init`, `migrate` and `roles sync` write the body SPEC §4 asks of their commits

- `init`'s scaffold commit had the subject `chore: scaffold codecrew` and no
  body, so a reviewer holding it to SPEC §4 — a housekeeping commit's body
  names the tool and its version — sent it back; four spoke PRs went back
  for it on 2026-10-09. `init` now writes a body naming the invocation
  (`--hub` only in spoke mode), the release `gh codecrew version` prints, the
  protocol the binary implements, each file it wrote, and the line
  `Housekeeping (SPEC §4); no task.` `migrate` writes the same shape, listing
  each move and each file written, and `roles sync`'s body, which named the
  verb and the release but not the protocol or the targets it was given,
  takes the shape too, keeping its line per file. Every line is held to the
  commit lint's 100 characters: the tool line wraps at a space, an
  `owner/repo` too long for any line is split after its slash, and a list
  past 20 files becomes a count.
- The commits these verbs leave to the operator carry the same body: the
  `git commit` `init` prints outside a git repository, and every `note:` that
  prints a commit to make by hand, now pass it as a second, single-quoted
  `-m`. `migrate`'s by-hand command, printed on a detached HEAD, also no
  longer stages the sources `git mv` already removed, which made it fail as
  printed. `CLI.md`'s three entries show the body each writes. (#397)

### `task finish` lets GitHub decide the merge, and names a required check nothing reports

- `task finish` merged through `gh pr merge`, whose client-side policy check
  refuses a pull request GitHub reports `BLOCKED` without asking — although
  the caller may hold the ruleset bypass GitHub would honour, and the only
  flags past it are `--admin`, which the protocol forbids a crew identity,
  and `--auto`, which merges after the protocol's one merge point. It now
  asks GitHub's merge endpoint (`PUT /repos/{owner}/{repo}/pulls/{n}/merge`,
  rebase, pinned to the head commit the gates read), so a bypass the caller
  holds is honoured and anything GitHub refuses is printed in GitHub's own
  words, exiting `1` with nothing after the merge done. The `--bypass` path
  makes the same request; its recorded comment is unchanged. The gates,
  their refusal codes and the comments posted are unchanged.
- When GitHub reports the pull request `BLOCKED` while every gate passed,
  `task finish` says so in a `note:` — under the `bypass actor` gate in the
  dry run, before the merge in the live run — naming the caller the merge is
  asked as, and the rule types in force on the base branch when they can be
  read.
- `task start` and `task finish` print a `note:` for each status check a
  ruleset on the base branch requires that nothing has reported — on the
  pull request's head at finish, on the newest pull requests into the
  default branch at start — saying no workflow in the repository reports
  it, so the merge will block or rely on a bypass until one does. A note,
  not a refusal; where the rules endpoint is unavailable (404 or 403 on a
  plan without rulesets) or the checks cannot be read, nothing is said
  (#395).

### The workflows run on a pinned ubuntu-24.04 image

- Every job in `.github/workflows/release.yml` and
  `.github/workflows/commitlint.yml` — the release build, "Go build and
  test" and "Lint commit messages" — now runs on `ubuntu-24.04` instead of
  `ubuntu-latest`, which becomes Ubuntu 26 from 2026-10-19
  (actions/runner-images#14748). The release build that produces every
  hub's assets moves image when this repository decides to, not when the
  label does (#380); a comment above each pin says so (#394)

### The contracts say what a task's start looks like when an App holds it

- The reviewer contract says what the evidence of `task start` is: the
  `**Started by**` comment on the task issue and the linked `task/<n>-…`
  branch. An App implementer's task carries no assignee, because GitHub
  accepts no App as one (CLI.md, `task start`), and the empty assignee
  field is not a finding — two reviews on 2026-10-09 requested changes on
  clean PRs for it (#390).
- The reviewer contract's housekeeping test cites the body `init` writes —
  the tool, its release and protocol, the files, and
  `Housekeeping (SPEC §4); no task.` — as the shape a tool-made
  housekeeping commit takes (#389).
- The implementer contract asks the PR body to link the start record on
  the task issue, so the reviewer never has to look for it. Hubs pick the
  new text up through `gh codecrew roles sync` once v2.1.1 ships (#399).

## [2.1.0] — 2026-09-24

The first protocol minor. 2.1 is additive: every pointer, layout and
recorded comment 2.0 accepted stays valid, a `codecrew: "2.0"` pointer is
current under it with nothing to migrate, and four refusal codes are added
with none repurposed. It carries M18's work on how much ceremony a change
costs. A requirement can be struck by a recorded coordination-layer
decision with `milestone strike`, and `milestone close` counts it as
terminal. A change with no decision in it — a tool's output — is
housekeeping, and travels as a reviewed `chore:` pull request with no task;
the milestone record takes the same light path. `roles sync` brings a hub's
contracts, and any repository's `.codecrew/AGENTS.md`, up to the embedded
text where they are absent or an earlier release's, and refuses a fork;
`status` reports a missing contract as well as a drifted one. The
doc-synthesizer's front-door obligation no longer assumes this hub's
documents. And because the CLI compares protocol majors only, so that a
binary a minor behind its hub runs without a word and fails closed later,
the scaffolded `.codecrew/AGENTS.md` now opens with a version check: a
dispatched agent compares the protocol `gh codecrew version` prints with the
hub pointer's `codecrew:` before its first verb, and upgrades or raises it
with the human. What an operator does: upgrade every seat's binary — every
machine and orchestrator that runs the verbs — with
`gh extension upgrade codecrew`, before running `roles sync` anywhere; then
run `gh codecrew status` in each repository and, where it reports a contract
or the agents file missing or at an earlier release's text, run
`gh codecrew roles sync` and deliver its commit as a housekeeping pull
request, which is how an existing project receives the version check. A
hand-written `.codecrew/AGENTS.md` is the project's own and is refused, not
overwritten; a hub whose record relied on the old doc-synthesizer text names
its front door in its own `doc-synthesizer.local.md`.

### A dispatched agent checks its CLI against the hub's protocol

- The CLI compares protocol majors only, so a binary a minor behind its
  hub's pointer runs without a word and fails closed later — on a verb it
  lacks, or a record it cannot read. The scaffolded `.codecrew/AGENTS.md`
  now opens with a version check, finished before any verb but
  `gh codecrew version` and `gh codecrew identity token`: compare the
  protocol `gh codecrew version` prints with the pointer's `codecrew:`
  field — the same major and a minor at least the pointer's; in a spoke,
  the hub's field, read with `gh api` under whatever auth the session has,
  or after minting the seat identity if that read is refused — and upgrade
  (`gh extension upgrade codecrew`) if you install the tools, otherwise
  raise it with `gh codecrew checkpoint` and stop; never mid-task. This
  hub's own `.codecrew/AGENTS.md` carries the same rule; SPEC §5 says the
  check is the dispatched agent's; the coordinator contract defines "the
  project's floor" as the protocol the hub pointer names, and upgrades
  between units of work, never inside an open dispatch.
- The scaffold's contract-drift bullet now matches SPEC §7 and `status`: a
  missing contract or one still at a release's text goes through
  `gh codecrew roles sync` as a housekeeping PR, and only a fork is
  reconciled in a task.
- `gh codecrew roles sync` now delivers `.codecrew/AGENTS.md` too, in a
  hub and in a spoke, by the rule it applies to contracts: it writes the
  file when it is absent or still an earlier release's scaffold, and
  refuses before writing anything when it is the project's own — the new
  code `AGENTS_FORKED`, or inside `CONTRACT_FORKED`'s detail when a contract
  is forked as well. `init` and `migrate` still write the file only when
  it is absent, so this is how an existing project receives the version
  check: the same housekeeping PR that syncs its contracts. With no
  arguments the verb takes every contract and the agents file in a hub,
  and the agents file alone in a spoke (where it used to exit with "spokes
  hold no contracts"); a role list leaves the agents file alone, and its
  path, `.codecrew/AGENTS.md`, names it. `roles diff .codecrew/AGENTS.md`
  shows the file against the embedded scaffold, and `status` prints an
  `agents file missing:` or `agents file drift:` line in hub and spoke.
  A hub whose `.codecrew/AGENTS.md` is hand-written, as this one's is,
  sees the drift line on every `status` and syncs its contracts by naming
  the roles.
- `scripts/contract-history` records every release's scaffold beside its
  contracts, evaluating the `agentsScaffold` constant from the release's
  source (`internal/gosrc`), since the scaffold is not a file at the tag;
  v2.0.0 to v2.0.2 shipped one text. The release guard checks those rows
  too. (#372)

### The milestone record takes the housekeeping light path

- The milestone record is no longer delivered as a task. SPEC §4
  Housekeeping admits it as the one change besides a tool's output that
  takes the light path: the protocol states its target (the document, its
  `ROADMAP.md` row, the front-door claims the milestone changed) and it
  synthesizes Decisions already on the trail. The doc-synthesizer commits
  `docs:` referencing the milestone issue, opens one PR with no closing
  keyword on that issue, gets the approval SPEC §4's table requires for the
  reviewer seat's routing (in pure solo, the operator's confirmation), and
  rebase-merges it; a record that needs a Decision of its own falls back to
  a task. Its Deviations, and any raised at the close, go on the milestone
  issue.
- `milestone close`'s `DOC_MISSING` gate is unchanged and checks presence,
  not provenance, deliberately; the SPEC and the doc-synthesizer contract
  say so, and its detail now names the housekeeping PR instead of the task
  ceremony. The reviewer contract checks the record's claim and its
  citations, which `milestone evidence` never reads; the coordinator
  contract dispatches the record with no task. The first-milestone guide
  no longer tells a solo operator to merge the record with
  `task finish --operator-confirm`. (#369)

### Housekeeping takes a reviewed light path, and `roles sync` reconciles contracts

- A change where a tool states the target and the diff is the whole
  decision — contracts to the embedded release, a bot's dependency bump, a
  formatter's fix — is housekeeping (SPEC §4): a `chore:` commit whose body
  names the tool, one PR, the review the reviewer seat's routing requires,
  and a rebase merge by its author, with no task, milestone, plan, verdict or
  record entry. SPEC §4 states the approval for each routing of the reviewer
  seat, pure solo included (the operator's confirmation on the PR), and
  assumes no ruleset. The implementer contract carries the exception and its
  test, the reviewer contract checks the claim and sends a misclassified PR
  back for a task, and the coordinator's review loop has the housekeeping
  row. A verb enforcing the gate was deferred to a backlog capture (#365).
- New verb `gh codecrew roles sync [<role>...] [--dry-run]` writes the
  embedded contract wherever the hub's is absent or an earlier release's
  unedited text — recognised by a table of every tagged release's contracts
  that `scripts/contract-history` generates — as one local commit, never
  pushed, on `codecrew-roles-sync` when run on the default branch. A contract
  that differs from every release's text is the project's fork: the verb
  refuses the new `CONTRACT_FORKED` before writing anything, naming `roles
  diff` for each, and naming roles syncs the others past it.
- `status` reports a contract the hub lacks (`contract missing:`) as well as
  one that has drifted, and names `roles sync` for a missing contract or a
  release's text and `roles diff` for a fork. `roles diff` says which of the
  two it is showing. The release workflow checks the table covers every tag
  before it builds. (#364)

### A requirement can be struck by a recorded decision

- `gh codecrew milestone strike <n> <ID> --decision <comment URL>` posts
  `**<ID> — struck.** <link>` on the milestone issue and never edits the
  body. It refuses `DECISION_UNRECORDED` unless the link is a comment on the
  milestone issue or one of its tasks carrying a `**Decision:**` or
  `**Gate resolved:**` record that names the ID, and `REQUIREMENT_UNDECLARED`
  for an ID the milestone does not declare. `--reinstate` posts the
  `reinstated` twin under the same checks, `--dry-run` shows every gate, and
  an ID already in the state asked for posts nothing.
- `milestone close` counts a struck requirement as terminal, whatever QA
  verdicts come before or after it. It counts only the coordinator seat's
  holder's lines and checks each one's link again, so a line posted by hand
  is held to the verb's check. The closing comment names the struck IDs, and
  the raw material now includes the milestone issue's own Decision records.
- `status` prints each strike under its milestone, a `note:` for one that
  does not verify, and a `note:` for a bold ID struck through in the body,
  which is still a requirement: the body's strikethrough is not a record.
- SPEC §4 says what a struck requirement is, §7 makes striking the
  coordination layer's rather than QA's, and §10 catalogues the two new
  codes (forty-five). The qa, coordinator and doc-synthesizer contracts
  follow, and CLI.md and the introduction name the verb. Adopts #348. (#362)

### The doc-synthesizer's front-door obligation holds in any hub

- The embedded doc-synthesizer contract obliged the record's PR to refresh
  "the README and the introduction" and named the introduction's release,
  verbs and refusal codes — this hub's documentation set, unsatisfiable in a
  hub without them, such as a blog. The obligation now reads "the hub's
  front-door documents, wherever they make claims the milestone changed",
  names no document, sends the list of which documents and claims to the
  hub's `.codecrew/roles/doc-synthesizer.local.md`, and says that an
  untouched front door means nothing to refresh. This hub's own specifics —
  the README's proof points, the introduction's release, verbs and refusal
  codes — moved into its extension, and `docs/extensions.md` shows them as
  an example. A hub that relied on the old text writes its front door into
  its own extension; upgrading reports the usual drift on
  `doc-synthesizer.md` until the contract is reconciled. No verb, refusal
  code or protocol version changes. (#363)

## [2.0.2] — 2026-09-23

The release that ships M16's work and M18's corrections together. M16's is
architecture with no surface and a reference: every call to GitHub now goes
through one venue interface, with a test that keeps it that way, and no verb's
arguments, output, writes or refusal codes move for it; `CLI.md` takes over
the verb detail SPEC §6 used to carry, beside the working-offline page, the
self-gating workflow for docs-only pull requests, the conventions for projects
with external contributors, and the M15, M16 and M17 records. M18's brings
text into line with what the CLI already did: SPEC §6's channel paragraph and
§10's no-pointer sentence, the introduction's `--dry-run` list and its `note:`
line, three printed strings that cited SPEC §6 for facts that have moved, and
a `--help` that now lists `identity new --no-route`. Refusal codes and exit
statuses are unchanged, the protocol stays at 2.0, and a repository already on
the 2.0 layout has nothing to do but `gh extension upgrade codecrew`.

### The introduction's `note:` line names the stream it is really on

- `docs/introduction.md`'s Refusal codes section said a `note:` line is on
  the same stream as the refusal, which is stderr. Most notes go to stdout
  beside the report they qualify; the sentence now says so and points at
  `CLI.md`'s Output channels for the ones on stderr, in agreement with SPEC
  §6. No verb's output changes. (#358)

### The SPEC and the docs say what the CLI does

- SPEC §6's channel paragraph no longer says `note:` lines are on stderr.
  A verb's notes go to stdout beside the report they qualify; the ones on
  stderr are the notes raised while the pointer is read and `identity
  token`'s, whose receipt and notes stay off stdout so it carries the token
  alone. `CLI.md`'s Output channels section, which already said so, now also
  names `identity token`'s stale-installation note, and no longer says
  stderr carries only three things: `--help`, the verb list after an unknown
  verb, and a bad flag's diagnostic are there too. No verb's output changes.
- SPEC §10's "any verb" sentence names `identity webhook` among the verbs
  that require no pointer, and says of those verbs what is true:
  they neither require nor validate one, while `identity token` reads one
  when present to prefer the hub's owner. `CLI.md`'s Common refusals and
  `identity token` sections say the same.
- `docs/introduction.md` names the four verbs that take `--dry-run`,
  `migrate` among them, and a drift test pins that list to the verbs whose
  flag set defines the flag. (#354)

### The CLI cites where the fact now lives, and `--help` lists `--no-route`

- **Three printed strings stop citing SPEC §6** for facts M16 moved out of it.
  The `GH_UNREACHABLE` detail's "version, help, and roles show/diff in a hub
  need no network" now cites `(CLI.md, Common refusals)`, where that sentence
  lives; both `HUB_UNREADABLE` details cite `(SPEC §5; CLI.md, Common
  refusals)` — §5 for routing failing closed, CLI.md for the any-verb row; and
  the two `**Operator confirmation:**` comments `task finish` posts cite
  `SPEC §5`, whose identity tiers carry the solo tier.
  `docs/working-offline.md` quotes the new `GH_UNREACHABLE` line.
- **`--help` shows `identity new --no-route`**, a flag the verb has always
  parsed and the usage screen never listed; `CLI.md`'s `identity new`
  synopsis carries it too, as the synopsis drift test requires.
- Refusal codes and exit statuses are unchanged, and `--help` differs from
  v2.0.1 only by that line and the `CLI.md` footer M16 added. (#355)

### The M17 record

- `docs/milestones/17-the-frontier-builds-the-coordinator.md` — the
  milestone that answered Anthropic's redesigned Projects with a
  codecrew.works post and one sentence on the front page, all of it in the
  spoke under the bedding-in rule. Seven Decisions and two Deviations, one
  change request and three standing approvals, and a QA round that found a
  full stop inside a quotation, a remedy task, and the verdict that
  supersedes it, counted at a stated instant. `ROADMAP.md` gains the M17 row.
  No release: v2.0.1 is still the shipped version. (#351)

### The M16 record

- `docs/milestones/16-bedding-in-the-venue-seam-and-the-reference.md` — how
  protocol 2.0 bedded in: the venue seam behind one interface, `CLI.md`
  replacing SPEC §6, the self-gating workflow for docs-only pull requests, the
  working-offline page, the external-contributor conventions and the blog's nav
  label, under a Goal whose rule was that nothing an operator or a seat sees
  changes. Twenty-five Decisions and eight Deviations, the requirement a verb
  refused into withdrawal, the milestone's one `checkpoint` gate, twelve review
  rounds and six `satisfied` verdicts, counted at a stated instant. `ROADMAP.md`
  gains the M16 row. No release: v2.0.1 is still the shipped version. (#340)

### The venue is one interface, and a test keeps it that way

- **Every invocation of `gh` and every GitHub REST or GraphQL call now goes
  through `tracker.Tracker`**, the one venue seam, in the one package that
  holds it. The calls `internal/cli` used to make past it — the `gh` version
  and the current repository, a team's members, an account's type, the
  App-manifest exchange, the App-JWT transport behind the mint and the webhook
  verbs, the record-link reachability check, and the branch-rule probe `init`
  runs, which was a raw `exec.Command("gh", …)` — are venue methods, and the
  venue's URL grammar is the venue's. `internal/gh` has exactly one importer.
  A test reads the source of every other package and fails on an
  `internal/gh` import, a `gh` exec, an `api.github.com` literal or a
  `github.com` URL, with one recorded exception: the documentation base URL
  `init` writes into the scaffold. Nothing an operator or a seat sees changes:
  no verb's arguments, output, writes or refusal codes move, and `GitHub` is
  the only implementation by design — another venue waits on community demand
  (#194), and nothing names one. (#326)
- **A fake venue for the tests** — `internal/tracker/faketracker` — implements
  the whole interface, records every call with its arguments, and answers from
  a per-method field a test scripts. The team-membership and evidence-walk
  tests use it in place of the stubs they kept of their own. (#326)

### Working offline

- `docs/working-offline.md` — which verbs run with no network (`version`,
  `help`, `roles show`/`roles diff` in a hub, and — the part that is not
  obvious — `init` and `migrate`, whose work is local files and one local
  commit), which wait and exactly what each prints when it cannot reach
  GitHub, and the recipe for work begun offline: plan and commit locally,
  then `task start`, then rebase your commits onto the linked branch it
  created. Every quoted line was read off the binary running in a network
  namespace with no route out; the branch reconciliation is the one that
  happened on this task, and `migrate --dry-run` is named as the one preview
  that completes with no network. Named in `docs/introduction.md`'s reading
  order and in the README's reference list, and guarded by a test that
  rebuilds each of the six texts the page quotes from the code that prints
  it. No verb changed. (#329)

### `CLI.md`, the reference for the verbs

- **A reference at the repository root** — `CLI.md`, beside `SPEC.md`: a
  section per verb carrying its synopsis, a paragraph of what it does, every
  option with its argument, default and effect, what it reads and what it
  writes, its `--dry-run` behaviour where it has one, the refusal codes it
  can exit with, its exit status and an example. Two sections ahead of the
  verbs carry what they share: the exit status and output channels, and the
  refusals every pointer-reading verb can raise. It is technical detail and
  nothing else — the protocol stays in `SPEC.md` and the orientation in
  `docs/introduction.md`. (#327)
- **SPEC §6 is a stub.** Its verb table and the gate sentences it carried
  are now `CLI.md`'s; §6 keeps its number, so §7–§13 keep theirs, and it
  still carries the exit-code contract and the `refused[CODE]: detail`
  channel, which are protocol rather than verb detail. The sentences
  elsewhere in the SPEC that cited §6 for a verb's behaviour cite `CLI.md`,
  as does `docs/platform-interop.md`. (#327)
- **Named where a reader is.** `--help`'s last line names `CLI.md` and links
  it, the README's opening lines and its "Read next" list carry it beside
  `SPEC.md`, and `docs/introduction.md` places it before the SPEC in the
  reading order; that page's "What exists" and refusal-code sections now
  defer the per-verb detail to it rather than restating it. (#327)
- **Two drift tests.** One parses `--help` and `CLI.md` and requires the same
  verbs with the same synopsis lines; the other parses `CLI.md`'s per-verb
  refusal lists and SPEC §10's "Raised by" column and requires them to agree
  in both directions. (#327)
- **The streams, as they are.** The reference says which stream each line
  goes to, per verb: a verb's `note:` and `warning:` lines are on its stdout
  beside its report, and stderr carries three things — the
  `refused[CODE]: detail` line, the notes raised while the pointer is read,
  and `identity token`'s receipt. SPEC §6's channel paragraph says notes are
  on stderr and is left as it stands; the disagreement is capture #337. (#327)

### Docs-only pull requests: the self-gating workflow, and why `[skip ci]` cannot pass the gate

- **`docs/first-milestone.md` §5 gains the self-gating workflow shape** —
  the recommended form once the gate is expensive: a cheap `changes` job that
  always reports (checkout, `git diff --name-only <base>...HEAD`, a docs
  gate measured in seconds) and the heavy job behind `needs:` and `if:` on
  its output, with the condition computed by the committed workflow from the
  diff and never from the commit message. Copy-pasteable, with the three
  things that make it hold up: gate the job and not the workflow (a workflow
  filtered by `on: … paths:` reports nothing, which is the absence
  `[skip ci]` produces — and GitHub reads that marker out of a commit
  message wherever it appears, so a commit that merely mentions it skips the
  run too), classify by allowlist so an unconsidered path defaults to code,
  and note that the reviewer reads the classification in the diff either
  way.
- **The `NO_CHECKS` refusal and `docs/introduction.md` say what satisfies
  the gate** — a check reporting `skipping` does, so the cheap path is
  discoverable from the refusal itself, while `[skip ci]` creates no check
  and is refused. `SPEC.md` §8 says the same in one sentence: a skipped
  check is a reported check, the platform's own fact. The code, the gate and
  the exit status are unchanged; only the detail line says more. (#328)

### Projects with external contributors

- `docs/introduction.md` gains a conventions section for a project whose
  issue list carries community reports beside protocol traffic: no issue
  template may auto-apply a `cc:` label — GitHub's triage floor keeps a
  read-only reporter out, and a template's `labels:` front matter is the one
  path around it — a community report is adopted with
  `task new --adopts`, never relabelled or rewritten in place, and the
  `labeled`-event workflow that would revert a `cc:` label applied below
  `maintain` is described and deliberately not shipped. Documentation only:
  no protocol change and no verb behaviour change. (#330)

### The M15 record

- `docs/milestones/15-v2-0-1-what-the-fleet-migration-taught.md` — the
  milestone that fixed what running v2.0.0 exposed and then shipped v2.0.1:
  `migrate` writing the root entry points a 1.x repo never had, an App that
  is no longer offered as an assignee, every listing read walking to the end,
  a CRLF body read as the LF one, the stale-branch report and the
  closing-reference note, the release, and the site's first blog post. Seven
  requirements, seven delivery tasks — one of them in the spoke — fourteen
  review rounds and one QA round in which every requirement came back
  `satisfied`. The M15 row is added to `ROADMAP.md`, and
  `docs/introduction.md`'s verb summary now names what M15 added to
  `task finish` and `status`. (#321)

## [2.0.1] — 2026-09-07

The first release after 2.0, and the first shaped by running it: every fix
below came out of migrating ten repositories onto the `.codecrew/` layout and
then working the new verbs on a milestone of their own — a permanent 403 on
every App-held seat, listing reads that stopped at GitHub's first hundred
rows, a body the web editor saved with CRLF that the record scans could not
read, a migration that left a spoke short of the root entry points `init`
writes, a skipped stale-branch sweep nothing made visible, and a pull request
body that closed two issues nobody intended. Every one of them an
implementation correction: the protocol stays at 2.0, nothing already recorded
on GitHub is reclassified, and a repository already on the 2.0 layout has no
migration step to take — `gh extension upgrade codecrew` and carry on.

### `status` names stale task branches, and nothing closes an issue by accident

- **`status` reports the stale task branches of the repo it runs in** — every
  `task/<n>-…` branch on the remote whose task issue is closed — beside the
  contract-drift and delete-on-merge notes. Each is named with the
  delete-or-keep verdict and reason the next `milestone close` would give
  it, computed by the very function the close's second sweep judges by, so a
  report and a sweep can never disagree. One prefix-filtered listing and one
  issue read per branch; a branch whose task is still open costs that read
  and nothing more; a branch whose task cannot be read is a `note:` and is
  left standing; a listing that ran past its page says so; a repository that
  could not be read at all takes the report's place with a `note:`, because
  the report's silence has to keep meaning clean. Nothing stale prints
  nothing. Between milestones this is the only place a skipped sweep is
  visible at all. (#310)
- **`task finish` says what else the merge would close.** Before merging —
  and in `--dry-run`'s listing — it prints `note: this PR would also
  close …` for every issue in the pull request's closing references that is
  not the task. GitHub parses the PR body as prose with its own parser, so a
  closing keyword written near an example ref becomes a real closing
  reference: PR #294 shipped two nobody intended. A note, never a refusal;
  no new refusal code. The read is advisory and so is its failure — a
  lookup that cannot complete is another `note:` naming the command that
  answers it by hand, and the merge goes ahead. (#310)
- **The contracts say it too.** The implementer contract now forbids a
  closing word before any ref but the task's own, anywhere in the body, and
  names the `gh pr view <n> --json closingIssuesReferences` check to run
  straight after opening; the reviewer contract makes those references
  something the review checks. (#310)

### A body saved with CRLF reads as the LF one

- **The tracker normalises `\r\n` to `\n`.** GitHub's web editor saves an
  issue, comment or PR body with CRLF, and the record scans read line by
  line: the `## Adopts` heading is matched as a line ending in `$`, which
  in Go matches only before `\n`, so a task body edited in the browser
  yielded no adoptions at all and `task finish` would have closed none of
  the captures the task adopted. The paragraph split behind the Decision,
  Deviation and gate scans had the same blind spot.
- **Applied in two places, because `Tracker` is an interface.** The
  GitHub-backed readers normalise where a body enters the package
  (`IssueBody`, `Comments`), and each exported scanner normalises at its
  entry, so a scanner reached with a body from anywhere else reads it the
  same way. No regexp changed; a table test reads every scanner three
  ways — an LF fixture and its CRLF twin, both fetched through the reader
  that fetches a body from GitHub, and the CRLF one again handed straight
  to the scanner — so each layer fails on its own when it is taken out.
  SPEC §4 says line endings are not part of the record grammar.
- **`task new` applies `cc:task`, and a test says so.** Every downstream
  gate reads that label; nothing asserted it was applied at creation, so a
  regression would have passed the suite and surfaced at the first refused
  `task start`. (#309)

### `migrate` writes the root entry points a 1.x repo never had
- `init` writes a root `AGENTS.md` and `CLAUDE.md` when they are absent, and
  `migrate` did not: it named an absent one under `action needed` and asked
  the operator to create it by hand. A protocol 1.x spoke never had either
  file, so five of the twelve repos in the v2.0.0 fleet migration landed on
  the 2.0 layout in a state a fresh scaffold would never produce.
- **An absent root entry point is CodeCrew's to write.** `migrate` now writes
  it from the same constants `init` writes it from — the mapping is stated
  once, so neither verb carries a copy of the bytes — in the same pathspec
  commit as the rest of the move, listed by `--dry-run` beside
  `.codecrew/AGENTS.md`.
- **The `action needed` block is for prose, not for missing files.** It names
  only a root file the repo already has that does not reach
  `.codecrew/AGENTS.md`: that one is the project's, and `migrate` still never
  rewrites it. With one condition left, `init` and `migrate` print the same
  block, and a kept `CLAUDE.md` whose `@AGENTS.md` import lands on an
  `AGENTS.md` the migration is about to write is not asked for — so the dry
  run and the live run report the same thing. (#306)

### Every listing read in the tracker walks the whole listing

- `Comments`, `SubIssues` and the milestone issue listing stopped at
  GitHub's first hundred rows. A milestone issue past a hundred comments
  therefore lost its *newest* ones — the comments latest-wins reads — and
  `milestone close` refused `VERDICT_MISSING` for a requirement whose
  satisfied QA verdict sat on a later page. Those three, and the
  open-PR-by-head listing the stale-branch sweep keeps a branch under, now
  page through to the end.
- **Two reads stay on one page, deliberately, and say so.**
  `RecentIssues` reads the newest page and only that: it is the
  created-issue floor of #195, and walking a repo's entire issue history
  would cost a request per hundred issues for a number the first page
  already carries. The task-branch listing reports `hasNextPage` instead,
  which is what the sweep's "swept in part" is built on (SPEC §6).
- The `gh` fake in the tracker's tests now pages the way the real `gh`
  does — the whole listing only when the call carried `--paginate` — so a
  reader that drops the flag fails the suite rather than passing on a
  fixture that fits in one page. (#308)

### `task start` does not offer an App as an assignee; `status` names the holder

- **The permanent 403 is gone.** GitHub does not accept a GitHub App as an
  issue assignee, so for every App-held seat `task start` made a call that
  could only fail and printed `note: could not assign @…[bot] (HTTP 403)`
  on every start — error-shaped output for a condition that was never an
  error. The routing table types the caller, so the call is no longer made:
  an `app:`-typed login, or any login carrying the `[bot]` suffix, is not
  assigned and nothing is said about it. A `user:`- or `team:`-typed caller,
  and the operator holding no seat, is still assigned, and a failure there
  is still a note — that one is a real failure.
- **`status` reads the holder off the record.** A task in progress or in
  review now shows the login from its latest `**Started by**` record — the
  only thing that says a task was started, and the login `task finish`
  holds to — rather than its first assignee. An App-run task names its
  holder for the first time, and after a handover the board names the seat
  that took the task over. The first assignee remains a display fallback
  for a task nothing records a start on; it is not an ownership signal.
  (#307)

### The M14 record

- `docs/milestones/14-adoption-tidy-and-the-v2-0-0-release.md` — the
  milestone that made the protocol do its own bookkeeping and then cut
  v2.0.0: adoption as a first-class link, `task finish` tidying the clone it
  ran in, the stale-branch sweep, the `cc:` label palette, the release and
  the fleet migration. Five requirements, six delivery tasks, thirteen review
  rounds, and the one `not satisfied` verdict that was answered with a
  Decision rather than a remedy. The M14 row is added to `ROADMAP.md`, and
  `docs/introduction.md`'s verb summary now names what M14 added to
  `task finish` and `init`. (#302)

### The hub carries the root entry points its own `init` writes
- Claude Code loads `CLAUDE.md` and never `AGENTS.md`, so the root pointer
  #257 added had nothing to reach it from in the harness this project is
  developed with: the hub had no `CLAUDE.md` at all. It now carries the
  file byte for byte as `init` scaffolds it.
- **Both root entry points are guarded.** A test reads the hub's own
  `AGENTS.md` and `CLAUDE.md` back off disk and compares each against the
  constant that writes it, so neither can drift from its scaffold in either
  direction — and the table is checked against `rootEntryPoints` both ways,
  so a third root file cannot arrive unguarded. (#299)

## [2.0.0] — 2026-09-06

Protocol 2.0, and the first release of the extension that speaks it.
Everything below merged through the protocol — a task, a plan, a PR, the
reviewer seat's approval, `task finish` — and is recorded on the linked
issues.

### What broke, and what to do

**Every CodeCrew-owned file now lives under `.codecrew/`.** The pointer
moved from `.codecrew.yml` to `.codecrew/config.yml`, and the role
contracts and their local extensions out of a root `roles/` into
`.codecrew/roles/`, hub and spoke alike: the framework had been writing
into the root of repositories it does not own, where `roles/` collides
with real project layouts. **A 2.0 binary refuses a 1.x repository** — a
root `.codecrew.yml`, or a root `roles/` holding one of the five
contracts, raises `refused[LAYOUT_LEGACY]` naming what it found and the
verb that moves the repo forward. There is no dual read and no
compatibility shim, so a repo stops working the moment the extension is
upgraded and stays stopped until it is migrated.

**Migrating a repository:**

1. `gh extension upgrade codecrew` (or `gh extension install
   radiusred/gh-codecrew`), once per machine.
2. In each repository, `gh codecrew migrate --dry-run` to see every step,
   then `gh codecrew migrate` — **hubs before their spokes**, because a
   spoke resolves its routing by reading the hub's `.codecrew/config.yml`
   and refuses `HUB_UNREADABLE` while the hub is still on 1.x.
3. `git show` — read the commit. The files move by `git mv`, so their
   history follows them; the part worth reading is the pointer's rewrite,
   which types every identity in the routing table.
4. `git push -u origin HEAD`, then open the pull request. `migrate` never
   pushes: landing the move is the operator's act.
5. If the output ends with an `action needed` block, paste the lines it
   prints into each root `AGENTS.md` or `CLAUDE.md` it names. A 1.x root
   entry point holds the old instructions and does not reach
   `.codecrew/AGENTS.md`; `migrate` never edits a file the project owns. A
   root entry point the repo does not have is written for you, from the
   same scaffold `init` uses (2.0.1, #306).

The move also brings the repository's `cc:` labels to the protocol's
defaults, and that step alone needs GitHub: a repository it cannot reach
gets a `note:` and the migration still stands, with a rerun as the
recovery.

**The other breaks need no action beyond that migration, which resolves
each of them.** Routing identities are typed — `app:`, `user:`, `team:`,
`~` — and a bare 1.0 value is refused `IDENTITY_UNTYPED`; routing fails
closed instead of degrading to an empty table, so a spoke that cannot
read its hub refuses rather than resolving every seat to the operator;
the agent entry point moved to `.codecrew/AGENTS.md`, with the root files
pointing at it; and three 1.0 shims are gone — `codecrew: "0.1"`, the
coordinator row inferred when a declared table omits it, and an assignee
standing in for a start record. One break is not about files at all: the
record grammar tightened, which reclassifies text already written on
GitHub — a gate is read per paragraph, only `**Gate resolved:**` resolves
one, verdict supersession is per comment, and a requirement ID must carry
its own milestone's number. Each has its own entry below.

### The `cc:` labels are created, and restyled by `migrate`, from the crew palette
- **Nothing defined the protocol's labels.** `cc:milestone`, `cc:task` and
  `cc:needs-decision` were created implicitly by the first
  `gh issue create --label` or `POST /issues/N/labels` that mentioned
  them, so they wore whatever colour GitHub generated and carried no
  description at all — and the first gate in a repository was an untested
  path. `init` now ensures all three exist, hub and spoke alike, and
  `checkpoint` defines `cc:needs-decision` before applying it. An existing
  label is never touched, colour and description included: a project may
  have restyled one deliberately, and nothing can tell that from a GitHub
  default.
- **The colours come from the crew images.** `cc:milestone` takes the
  mark's cyan `#01d4ff`, `cc:task` the test seat's `#92edff` — the same
  hue, lightened, a task being part of a milestone — and
  `cc:needs-decision` the review seat's `#f0aeff`, because a gate is a
  question for a human and review is the seat whose job is asking one. The
  pairing is chosen for the two that co-occur on a gated task issue. SPEC
  §4 carries the table as the protocol's defaults; only the names are
  protocol.
- **`migrate` restyles; `init` does not.** The one-shot move to the 2.0
  layout now brings the three labels to the defaults whatever they were
  wearing, creating the missing ones and reporting each — the one place
  the protocol overwrites a label's styling. A 1.x repository's `cc:`
  labels were all created implicitly, so leaving them is leaving the
  migration half done, and the migration's promise is a repository
  indistinguishable from a fresh 2.0 `init`. `--dry-run` lists the
  creations and restyles beside the file steps and writes neither. The
  asymmetry is deliberate, and SPEC §4 puts the weight on `init`: `init`
  is the verb that reruns on a repository whose labels somebody may have
  chosen, so it leaves them; the *move* `migrate` performs happens once,
  on a repository whose labels nobody chose.
- **A GitHub failure never reaches the local work, and a rerun finishes
  it.** An unreadable label listing, a refused write, a `gh` that cannot
  name the repository, or a directory that is not a git repository yet is a
  `note:` line and nothing more — the files are written, the scaffold or
  the move is committed, and no verb ever refuses over a label.
  `checkpoint` degrades the same way: a creation that fails still raises
  the gate, since applying an unknown label creates it implicitly as
  before. What that leaves behind is recoverable rather than permanent:
  `migrate` on a repo already on 2.0 moves nothing and still runs the label
  step, and it runs on the two paths where the commit never happens — a
  detached HEAD, and a commit `git` refused — so "the files moved" and "the
  labels were done" are never two different answers. SPEC §6 says the
  *move* runs once and a rerun repeats the label step alone, and §4 accepts
  what follows: a `cc:` label restyled deliberately after the migration is
  set back to the defaults by the next `migrate`, previewed by `--dry-run`
  and named in the receipts, with `init` — which never touches an existing
  label — as the verb a project reruns instead.
  (#283, #267)

### A close sweeps the branches earlier closes left behind
- **`milestone close` no longer walks past a stale task branch.** The sweep
  visited only the closing milestone's own tasks, so a branch whose task
  shipped under a milestone that closed before the sweep worked — or whose
  delete failed once — was invisible to every later verb and stood forever:
  `radiusred/numberguess` still carries two of them from closes on 2026-08-28
  (#167). A second pass now follows the milestone's own: one prefix-filtered
  listing of each repo's `task/<n>-…` branches — the hub the milestone issue
  lives in, and every repo its tasks name — and every branch whose task issue
  is closed judged by the same two delete conditions the milestone's own meet
  (its PR merged and the tip still at the merged commit, or no open PR and
  nothing beyond the default branch), which is also the only test that
  catches a rebase-merged branch. What goes is named in the closing comment
  under its own sentence, `Swept from earlier closes: …`; a branch with
  unmerged commits, or one whose task is still open, is named and left with
  the reason. Bounded: one listing per repo, and an open task's branch costs
  a single issue read. `--dry-run` lists them beside the milestone's own and
  writes nothing, and the milestone's own branches are never revisited by the
  second pass. Two guards make the wider candidate set safe: a branch about
  to go because no PR is open is checked once more against the pull requests
  whose head it is — whatever they close, which is the relation a task's own
  closing PRs cannot see — and a candidate the verb could not read at all is
  reported and left standing, never deleted. A repo with more task branches
  than one listing holds is swept in part and says so. (#273)

### A task adopts a backlog capture, and the merge closes it
- **`task new --adopts <ref>[,<ref>]`** records the backlog issues a task
  takes up: repeatable and comma-separated, a bare number resolving against
  the task's own repo and `owner/repo#n` naming one anywhere. The refs go
  into an `## Adopts` section of the task body and each capture gets a
  comment naming the task. Every ref must be an open issue, checked before
  anything is created — `refused[ADOPT_NOT_OPEN]` for one that cannot be
  read as much as for one already closed — so a refusal leaves no
  half-adopted task; duplicates collapse, and a comment that fails once the
  task exists is a `note:`, the body carrying the link either way.
- **`task finish` closes them after the merge**, each with a comment naming
  the task, the pull request and the commit the merge left on the default
  branch. Nothing there refuses, because the merge has happened: a capture
  already closed is reported, and one that cannot be closed is a `note:`
  naming it. `--dry-run` lists each capture it would close, and each it
  would skip, beside the branch it would delete.
- **The section is read strictly**, since what it lists is closed after a
  merge where nothing can refuse: the heading counts only as a heading, so
  prose quoting `## Adopts` cannot shadow the real section (a task about
  this feature quotes it); only the ref at the head of a list line is an
  adoption, the prose after it being the capture's title; and the body is
  read through `StripCode`, so a ref inside a code span, a fenced block or
  an indented one is content, exactly as it is for the verdict scan and the
  citation walk (M13-R6).
- The protocol now does the bookkeeping the link already describes: an
  adopted capture stays open exactly as long as the task carrying it, and no
  PR body has to remember a `Closes` line for one. Every hub milestone since
  M3 closed with a manual sweep of the captures it had adopted, or forgot
  one. SPEC §4 says what adoption means, §6's `task new` and `task finish`
  rows say what the verbs do, and the coordinator and implementer contracts
  follow (#270, closing #193).

### `task finish` tidies the clone it ran in
- **The local task branch goes with the remote one.** `task finish` merged
  the PR and deleted the head branch on GitHub, and left the operator
  standing on a local branch whose upstream had just vanished — eighteen of
  them after one milestone close, all safely merged, none deletable with
  `git branch -d` because a rebase-merge rewrites the commits (#192). The
  verb now finishes the job in the clone it runs in: it fetches with
  `--prune`, switches off the task branch to the default branch,
  fast-forwards that branch to the merge, and deletes the local task
  branch, printing every step. The force-delete is allowed on two grounds
  only — the branch sits at the commit GitHub merged, or it is contained in
  the fetched default branch — so a branch with an unpushed commit is named
  and kept, and a local default branch that has diverged is named and left
  alone. Outside a repository, in a clone of another repo, or with no local
  branch of that name, nothing happens and nothing is printed; `--dry-run`
  names the local steps beside the remote gates without fetching or moving
  a ref. The CLI can only tidy the clone it runs in — a multi-clone setup
  still sweeps the others, and `docs/identities.md`'s cleanup guidance now
  tells the remaining remote refs (`git branch -r`) from the local branches
  left in each clone (`git branch`), the ones kept for their commits
  included (#271).

### The M13 record
- `docs/milestones/13-protocol-2-0-the-codecrew-layout-and-what-rides-with-it.md`
  — the milestone document for "Protocol 2.0: the .codecrew/ layout and what
  rides with it": the layout move and the two fresh-context scans that decided
  what rode with it, the operator's Decision adopting seven findings into
  requirements and blessing four surfaces permanent, and the release struck out
  to M14 (#269) seven minutes after the milestone opened, so nothing shipped
  here. Then the eight requirements as delivered — `.codecrew/` everywhere and
  `LAYOUT_LEGACY`, `gh codecrew migrate`, the entry point standing on its own,
  typed identities, routing that fails closed, the tightened record grammar,
  the 1.0 shims removed with the exit-code contract and the forty-two-code
  table in SPEC, and the two captures that rode along — with the twelve change
  requests behind them, the approval a rebase dismissed, the reviewer seat's
  harness deviation, the two review bodies that reached GitHub as an
  unexpanded file reference, and the three QA rounds in which M13-R6 was
  verdicted `not satisfied` twice and remedied twice before it stood. The
  ROADMAP row is added Done, and the boundary refresh names what is on `main`
  and unreleased in both `README.md` and `docs/introduction.md`, while the
  introduction's shipped-release claim stays v1.2.0. Docs only. (#284)

### An indented code block opens wherever it would not interrupt a paragraph
- **A verdict quoted under a heading is content too.** `StripCode` opened an
  indented code block only after a blank line or at the start of the text,
  so `### Example` followed straight by a four-space verdict line still
  counted that line as a verdict and hid the real one below it. CommonMark
  restricts the form in one way only — indented code may not interrupt a
  paragraph — so a block now opens after a blank line, the start of the
  text, an ATX heading, a thematic break, or any line of a fenced block,
  and a prose line still prevents one, which keeps an indented paragraph
  continuation and a list item's continuation as prose. Headings and
  thematic breaks count as openers only below four columns of indentation,
  where CommonMark still reads them as such (#288).

### Indented code blocks are code, for verdicts and for citations
- **A verdict quoted in a four-space indented block no longer counts as a
  verdict.** `StripCode` blanked Markdown's inline spans and fenced blocks
  but not its third code form, so a QA comment that quoted an earlier
  verdict as an indented block — the shape a paste picks up when nobody
  reaches for backticks — superseded the verdict written below it. It now
  strips a run of lines indented four columns or more (a tab counting to
  the next multiple of four) that ends at the first non-blank line indented
  less than four; blank lines inside the run belong to it. One rule, one
  implementation, so the citation walk stops reading a URL in an indented
  block as evidence in the same commit. A line that continues a paragraph or
  a list item is not a block, because a paragraph is already open;
  indentation is measured from column 0, not from a list item's own content
  column (#285). Where such a block may open is the entry above (#288).

### The 1.0 shims deleted, and the machine contract written down
- **Breaking (protocol 2.0).** Three pieces of 1.0 scar tissue are gone,
  each of them a behaviour an adopter could have depended on, which is why
  they go at a major and not later (#254, the Claude scan's findings 1, 9
  and 10; the Codex scan's finding 4).
- **`codecrew: "0.1"` is no longer accepted.** A 1.x binary took the
  pre-1.0 form of the same conventions with a note to update the field. It
  is two majors back now, and its repo is on the 1.x layout, so it meets
  the same `gh codecrew migrate` refusal every older pointer meets. A
  pointer with no `codecrew:` field is still assumed current, with a note —
  kept deliberately, not by omission: under 2.0 the pointer lives at
  `.codecrew/config.yml`, so the file's own path is proof of the layout it
  speaks, and a 1.x repo has no such file to reach the check with.
- **A declared routing table names every seat.** `role coordinator`
  resolved to `~` when a declared table had no such row, because the row
  arrived after 1.0 hubs had scaffolded their tables. `init` scaffolds it
  and `migrate` writes it into a 1.x table, so the special case's only
  remaining effect was to infer a holder for a seat the table does not
  name; it now errors as any other missing role does. A table that declares
  nothing at all is unaffected — every seat, coordinator included, is the
  operator's.
- **An assignee is not a start record.** `StartedBy` fell back to a task's
  first assignee "for tasks started before the record existed", giving
  every assigned-but-never-started task an implicit owner for the ownership
  gate. Deleted — and with it the gate's old reading of an empty owner as
  "nobody to hold anyone to": `task finish` on a task with no
  `**Started by**` record now refuses `refused[NOT_OWNER]`, its detail
  naming `gh codecrew task start`. `--bypass` still overrides, recorded
  with wording that says there was no start rather than naming a starter
  that does not exist.
- **The exit-code contract, in SPEC §6.** Every failure exits 1 — a
  refused gate, a bad flag, an unreachable GitHub — and no exit-code
  taxonomy is coming within this major, because a status finer than
  "this did not happen" would break every caller already asserting on 1 the
  day it arrived. The machine channel is the `refused[CODE]: detail` line
  on stderr: the code is the branch point, the detail is prose for a human
  that nothing should parse, and a `note:` line is advisory. Written down
  because silence is what makes a later change breaking.
- **Every refusal code in one table, in SPEC §10.** All forty-two — the
  code, the verbs that raise it, one line of meaning — under the stability
  promise that already lived there. `docs/introduction.md` carried a second
  catalogue of the same codes and now points at the table instead: three
  tasks in this milestone alone had to edit both, which is the drift a
  single list exists to prevent. A test holds the table, the count SPEC
  states, and the `refuse("CODE"` sites in `internal/cli/` to the same set,
  so a verb cannot add a code without its row.
- SPEC §6's `task finish` row also gains `--operator-confirm`, which was in
  the usage string and load-bearing for the solo tier but missing from its
  signature. (#261)

### `gh codecrew migrate`: the one-shot move to the 2.0 layout
- The verb that moves a protocol 1.0 repo — hub or spoke — to the 2.0
  layout, once, in one local commit it never pushes. It reads no pointer,
  so it is exempt from the protocol check the way `init` is: the repos it
  exists for are exactly the ones every other verb now refuses. It runs at
  the repository root, and `--dry-run` prints every step and writes
  nothing. The steps an adopter runs are under *Protocol 2.0: the
  .codecrew/ layout* below.
- **What it moves.** `.codecrew.yml` to `.codecrew/config.yml`, and out of
  a root `roles/` only the ten names CodeCrew owns — the five role
  contracts and their `<role>.local.md` extensions — into
  `.codecrew/roles/`, by `git mv`, so the history follows the files; the
  emptied directory is removed. A root `roles/` is read at all only when it
  already holds one of the ten, so a project's own `roles/` (Ansible's, the
  collision the layout move exists to end) is never touched. Once the
  directory is CodeCrew's, an entry outside the ten refuses
  `refused[FOREIGN_ROLES_DIR]` naming it: migrate does not guess which
  files it owns.
- **What it writes.** `.codecrew/AGENTS.md`, the 2.0 entry point, when the
  repo has none — under 1.x those instructions lived in the root
  `AGENTS.md`, which belongs to the project, so a tree migrated without it
  would be on the 2.0 layout with no 2.0 entry point. The root `AGENTS.md`
  and `CLAUDE.md` are then treated exactly as `init` treats a kept one: one
  that already reaches `.codecrew/AGENTS.md` asks for nothing, one that
  does not is named under an `action needed` heading with the exact lines
  to paste, and neither is ever rewritten.
- **What it rewrites.** The pointer, in place: `codecrew: "2.0"`, a
  `coordinator` row when the table declares none, and every identity typed
  per the grammar above. A bare 1.0 value is typed by asking GitHub what it
  is — `users/<login>`, then `users/<login>[bot]`, since a 1.0 table wrote
  an App as its bare slug while the App's account carries the suffix — and
  a value that answers to nothing, to both a user and an App, or to an
  organization refuses `refused[IDENTITY_UNRESOLVED]` rather than encoding
  a guess in the routing table. The rewrite keeps the file's comments,
  blank lines and key order: the pointer is a file its project maintains.
- **What it refuses.** `BOTH_LAYOUTS` when the two layouts overlap — a 2.0
  pointer beside the 1.x one, or a 2.0 file already sitting where a 1.x one
  would move — naming what it found; `MIGRATION_UNSUPPORTED` when the
  pointer's protocol major is not 1, naming the version; `SPOKE_ROUTING`
  when a 1.x spoke's pointer carries a `roles:` block — 1.0 allowed the
  shape, 2.0 does not, and the rows are the operator's routing to move or
  delete rather than migrate's to drop; the two above; and
  `GH_UNREACHABLE` when the identity lookup could not reach GitHub at all,
  never folded into the value's own refusal. Every refusal is raised before
  anything is written, and the one rename that may skip `git mv` is a
  source git does not track. A repo already on
  2.0 says so, moves nothing, commits nothing and exits 0, so a rerun is
  safe — from #283 it still runs the label step there, so the rerun is
  also the recovery when that step could not reach GitHub.
- SPEC §6 carries the verb's row and §10 names it; `docs/introduction.md`
  gains the four codes (thirty-eight → forty-two, with the README's count).
  (#256)

### Routing fails closed
- **Breaking (protocol 2.0).** A spoke that cannot read its hub's
  `.codecrew/config.yml` now refuses `refused[HUB_UNREADABLE]`, naming the hub
  and the path, instead of degrading to its own empty table. An empty table
  resolves every seat to `~`, so the old fallback silently turned `task
  finish`'s holder-review gate into "any non-author approved" and `milestone
  close`'s verdict count into "anyone commented" — the two gates the protocol
  exists to enforce, failing open on a 404. The `.codecrew/` move guarantees
  that 404 for a whole migration window, in both directions of skew (#254,
  the Claude scan's finding 2). A hub that reads fine and declares no table is
  a different condition and is still legitimately `~` everywhere.
- The routing table is resolved once, at load, so no verb can consult an
  unresolved one: a hub reads its own pointer from disk — no fetch, so a hub
  resolves roles with the network down — and a spoke always reads the hub's.
- **Breaking (protocol 2.0).** The protocol-version check becomes
  topology-wide: a spoke reads the hub pointer's `codecrew:` major on that
  same fetch, and a major differing from the one the binary implements refuses
  `PROTOCOL_MISMATCH` naming both sides. One project speaks one protocol
  major.
- **Breaking (protocol 2.0).** A spoke's pointer carrying a `roles:` block is
  refused at load with `refused[SPOKE_ROUTING]`, naming the hub and the rows.
  The hub carries the one table; a copy in a spoke either silently outranks it
  or goes stale, and the protocol will not pick a winner (#254, finding 8).
- GitHub being unreachable — no route, no DNS, no credentials — is now its own
  `refused[GH_UNREACHABLE]`, never reported as a missing hub table and never a
  bare `gh` error. The classification was read off the installed `gh` rather
  than guessed, and is narrow on purpose: an HTTP 403 or 404 means GitHub
  answered. `codecrew version`, `codecrew help`, and `roles show`/`roles diff`
  in a hub read only local and embedded files and keep working with the
  network cut; from a spoke `roles show` needs the hub and raises the new code
  cleanly.
- SPEC §5 states that the hub carries the one table and §6 loses "A hub's
  routing table fetched from a spoke is advisory and is not checked", stating
  the checks in its place; the coordinator contract says what to do with the
  new codes; the introduction's refusal-code list gains three (thirty-five →
  thirty-eight, with the README's count). (#259)

### The entry point stands on its own
- **Breaking.** The CodeCrew instructions move out of the root `AGENTS.md`
  and into `.codecrew/AGENTS.md` — CodeCrew's file, in CodeCrew's directory,
  which a later `init` or `migrate` rewrites whole without touching a line
  the project wrote. The root `AGENTS.md` `init` scaffolds is now a two-part
  pointer at it: one sentence naming the path, for a harness that reads
  plain markdown, and a bare `@.codecrew/AGENTS.md` import, which Claude Code
  resolves transitively through `CLAUDE.md`'s `@AGENTS.md`. Neither form
  alone reaches every harness, so the scaffold carries both. `CLAUDE.md`
  imports `AGENTS.md` as before.
- **A spoke gets the entry point too** — `.codecrew/AGENTS.md`, the root
  pointer and `CLAUDE.md` — because an agent is dispatched into a spoke
  exactly as into a hub and needs the same file to land on. What stays
  hub-only is what the hub owns: the roadmap, the contracts and their
  extensions.
- **A kept `AGENTS.md` or `CLAUDE.md` is no longer only reported.** `init`
  keeps an existing root entry point untouched, as it keeps every existing
  file, and — when that file does not already reach `.codecrew/AGENTS.md` —
  prints the exact lines to paste into it, byte for byte the ones its own
  pointer carries, under an `action needed` heading naming each stranded
  file, last in its output. Instructions on disk that nothing arrives at
  were the one skip that left a project incomplete. A kept file that already
  arrives — the pointer `init` wrote on an earlier run — asks for nothing,
  so a rerun stays idempotent in what it says as well as in what it writes.
- This hub's own entry point follows the same shape, and SPEC §3, §6, §7 and
  §10, the README, `CONTRIBUTING.md`, `docs/first-milestone.md`,
  `docs/introduction.md`, `docs/identities.md` and `docs/extensions.md`
  follow. (#257)


### Protocol 2.0: the .codecrew/ layout
- **Breaking.** Every CodeCrew-owned operational file moves under
  `.codecrew/`: the pointer from `.codecrew.yml` to `.codecrew/config.yml`,
  the role contracts and their local extensions from `roles/` to
  `.codecrew/roles/`, in hub and spoke alike. The framework had been writing
  into the root of repositories it does not own, where `roles/` collides with
  real project layouts (Ansible's, for one). `init` writes the new tree,
  `config.Load` walks upward for the new pointer — reporting the directory
  that *contains* `.codecrew/`, so every path is still resolved from the repo
  root — and drift, `roles diff`, `roles show`, the spoke's hub fetch and the
  contract provenance stamp all read and name it. The human-facing record
  does not move: `ROADMAP.md`, `docs/milestones/`, `AGENTS.md` and
  `CLAUDE.md` stay at the root. The protocol version is `2.0`, and `init`
  writes it.
- **A 2.0 binary refuses a 1.x repo; it does not read one.** A root
  `.codecrew.yml`, or a root `roles/` holding one of the five contracts, with
  no `.codecrew/config.yml` above it, refuses `refused[LAYOUT_LEGACY]` naming
  what was found and `gh codecrew migrate` — the one-shot verb that moves a
  repo forward, arriving in this release. There is no dual-read and no
  compatibility shim anywhere. `init` reads no pointer, so it is exempt from
  the protocol check, but it raises the same refusal rather than writing a
  second layout beside the first.
- `PROTOCOL_MISMATCH` stops being symmetric: a pointer ahead of the binary
  asks for an extension upgrade, one behind it is told the repo predates this
  protocol and is moved with `migrate`. Neither wording asks anyone to edit
  the version field by hand — it describes the repo rather than choosing for
  it.
- This hub's own files moved in the same change, the embedded contracts being
  built from them. SPEC §3 (paths, and the blessing of the single `hub:`
  field: a spoke belongs to one hub, and a task created in a spoke by another
  hub's milestone resolves its hub through its parent milestone, not the
  pointer — #177), §5, §6, §7 and §10 follow, as do the five contracts,
  `AGENTS.md`, the README and the docs; the introduction's refusal-code list
  gains `LAYOUT_LEGACY` (thirty-four → thirty-five, with the README's count).
  (#255)
- **Moving a repo forward.** Upgrade the extension, then migrate each repo —
  hub first, since its `.codecrew/roles/` is what spokes read:

  ```
  gh extension upgrade codecrew     # or: gh extension install radiusred/gh-codecrew
  gh codecrew migrate --dry-run     # every step, nothing written
  gh codecrew migrate               # the move, in one local commit
  git show                          # read it: the pointer's rewrite is in there
  git push -u origin HEAD           # migrate never pushes; open the PR yourself
  ```

  `migrate` ends with an `action needed` block whenever a root `AGENTS.md`
  or `CLAUDE.md` the repo already has does not yet reach
  `.codecrew/AGENTS.md` — a 1.x root entry point holds the old
  instructions, so it usually does not. Paste the two lines it prints into
  each file it names; migrate does not edit them itself. One the repo does
  not have it writes itself, from `init`'s scaffold (2.0.1, #306; 2.0.0
  reported an absent file under the same block).

  The move also brings the repo's `cc:` labels to the protocol's defaults —
  created where missing, restyled where a 1.x repo had them from implicit
  creation — reported after the commit and listed by `--dry-run`. It needs
  GitHub, and a repo it cannot reach gets a `note:` and the migration
  stands. Rerunning `migrate` is then the recovery: a repo already on 2.0
  moves nothing and still does the labels, printing `labels already at the
  protocol defaults` when there is nothing left to do (#283).

  `migrate` is described in its own entry above. (#256)

### Typed identities in the routing table
- A routing row's `identity` now names the kind of GitHub principal that
  holds the seat: `~` (the operator, and any session acting under the
  operator's own auth), `app:<slug>` (a GitHub App), `user:<login>` (one
  named human) or `team:<org>/<slug>` (any member of the team). **Breaking
  (protocol 2.0):** a bare value — a 1.0 table's `my-org-coder` — is
  refused at load with `refused[IDENTITY_UNTYPED]`, naming the row and the
  four forms; `gh codecrew migrate` rewrites an existing table (#256).
  An App slug and a username are the same string, so a 1.0 table could not
  say which a seat held, and the protocol treats them differently (#254,
  M13-R4).
- What the kind decides, instead of being guessed from the value's shape:
  a crew identity — refused `--operator-confirm` and `--bypass` — is now
  the `app:`-typed holders and `[bot]` logins only, so a human holding a
  seat (`user:`, or a member of a `team:`) keeps the operator's acts where
  before every routed login was refused; role holding matches an App with
  or without its `[bot]` suffix and a user exactly; a team is a `team:`
  row rather than any value containing a slash.
- `gh codecrew role <name>` prints the typed value (`app:radiusred-checky`),
  and the new `--login` prints the handle a review request can name — the
  login for `user:`, `<org>/<slug>` for `team:` — and nothing at all for an
  App or the operator, which is the implementer contract's whole branch at
  PR creation. `identity new` routes and prints `identity: app:<slug>`.
- SPEC §5 carries the grammar as a table and §6's every-verb row the new
  code; `docs/identities.md`, `docs/introduction.md`,
  `docs/first-milestone.md`, `docs/platform-interop.md`, the README's
  worked example, this hub's own routing table and the five role contracts
  follow. `init`'s scaffolded routing table teaches the four forms too,
  so a fresh hub is never told to write a value its own binary refuses.
  (#258)

### The record grammar, tightened
- Four rules about what recorded text *means*, each a protocol-2.0 break:
  text already written on GitHub is reclassified, which is why they ride a
  major.
- **A gate is read per paragraph.** `**Gate raised:**` counts anywhere in a
  comment, exactly as `**Decision:**` does. A gate raised as a comment's
  second paragraph used to be invisible to `task finish`, so
  `GATE_UNRECORDED` never fired for it.
- **Only a `**Gate resolved:**` record resolves a gate, and per gate.** A
  resolution answers every gate raised before it and still open — one
  comment may still answer several questions — and never one raised after
  it; a bare `**Decision:**` on any subject no longer clears every gate on
  the issue, which is what SPEC §8 always said. The `cc:needs-decision`
  label stays the hard block.
- **Verdict supersession is per comment.** The latest comment carrying a
  verdict for a requirement ID wins, and the first verdict for that ID
  inside it counts, so a QA comment may quote the verdict it supersedes
  without superseding itself. Code spans and fenced blocks are stripped
  before the scan, so the record-reading rule is now the citation-reading
  rule — `stripCode` moved from `internal/cli` to the tracker package as
  `StripCode`, one implementation serving both.
- **A requirement ID under `## Requirements` carries its milestone's own
  number.** `milestone close` and `milestone evidence` refuse the new
  `refused[REQUIREMENT_ID_MISMATCH]`, naming every offending ID, before a
  verdict can be counted against a requirement belonging to another
  milestone; `status` prints the same condition as a line rather than
  dying, because it reports the board rather than gating it.
- SPEC §4, §6 and §8, the qa and implementer contracts, and the
  introduction's refusal-code list (thirty-two → thirty-three, with the
  README's count) follow. (M13-R6, #260)

### Two captures from the field: status between milestones, evidence after a close
- `status` no longer stops at `no open milestones in <hub>`: that line replaces
  the board and the gates section, and the two advisory checks below it still
  run — the delete-branch-on-merge note and the contract-drift report. Drift is
  purely local (the hub's `.codecrew/roles/` against the contracts embedded
  in the binary) and has nothing to do with milestone state, and the quiet
  period between milestones is exactly when an operator reconciles a fork
  against a
  new release; a hub in that state had shown no drift line while
  `roles diff` showed the divergence (#253).
- `milestone evidence <n>` resolves a closed milestone too, reading the hub's
  milestone listing regardless of state under the same `M<n>:` title rule, and
  prints a note naming it as closed before the citation report. A reviewer
  checking M11's shipped record had been refused `NOT_FOUND`; link rot in a
  finished record is what the verb is most useful for. `refused[NOT_FOUND]` now
  means no milestone carries that number in either state, and `milestone close`
  and `status` keep their open-only reads (#250).
- SPEC §6's `status` and `milestone evidence` rows and the introduction's
  refusal-code list follow. (#262)

### The M12 record
- `docs/milestones/12-v1-2-0-and-the-field-fixes-behind-it.md` — the
  milestone document for "v1.2.0 and the field fixes behind it": the changelog
  flip and the introduction at the boundary, the annotated tag cut by the
  implementer identity fourteen seconds after the flip merged, the release run
  and its five assets, and the operator's verification of the installed binary;
  then the three fixes that merged behind the tag and ride the next release —
  `task new` reading the newest issues and retrying before `NOT_FOUND`,
  `milestone close` refusing `MILESTONE_GATED` while the milestone issue
  carries a gate, and `milestone evidence` checking citations rather than every
  URL — with the four review rounds on the close help line, the round-one
  verdict relayed after a machine crash and recorded as the milestone's one
  Deviation, the three captures adopted and closed and the one filed. The
  ROADMAP row is added Done, and the boundary refresh of `README.md` and
  `docs/introduction.md` found no stale claim to fix. Docs only. (#251)

### milestone close refuses while the milestone issue carries a gate
- `milestone close` reads the milestone issue's own labels and refuses
  `MILESTONE_GATED` while `cc:needs-decision` is on it — a requirement-level
  question raised there by `checkpoint` (#200) could until now stay open
  while the milestone closed under it (#219). The gate is the close's
  second, after "milestone open" and before "tasks closed", named "no gate
  raised" as `task finish`'s is; `--dry-run` prints the gate line and marks
  the rest not reached. `checkpoint`'s milestone-issue comment and receipt
  say the close refuses, beside `status` listing the gate. SPEC's
  `milestone close` row and §8, the introduction's refusal-code list
  (thirty-one → thirty-two, with the README's count) and the coordinator
  contract follow. (#244)

### A link is a citation; code is content
- `milestone evidence` checks the links a record cites — a URL in prose or
  in a Markdown link — and not every URL in it: a URL inside an inline code
  span or a fenced code block is content, a probe target that is unreachable
  by design or a hostname in a verbatim command or error string, and is not
  scanned. Two NXDOMAIN-by-design hosts quoted as curl targets in a survey
  comment had refused a complete record on radiusred/ops. An unreachable
  citation now splits two ways: a github.com link that does not resolve is
  still `EVIDENCE_UNREACHABLE`; any other host prints a `warning:` line and
  the verb passes, so a dead external link is visible to the qa seat without
  blocking it. The SPEC row, the qa and doc-synthesizer contracts and the
  introduction state the rule — write a probe target in code, write evidence
  as a link. (M12-R4, #222, #245)

### task new waits for a milestone the listing has not caught up with
- `task new --milestone <n>` no longer trusts a single read of the
  open-milestone listing. When the listing lacks `M<n>` it reads the hub's
  newest issues regardless of label and accepts an open `M<n>:` issue carrying
  `cc:milestone` there; failing that it waits two seconds and reads both
  again, three reads in all, before `refused[NOT_FOUND]` — whose detail now
  says the listing can lag a milestone created seconds ago. A milestone found
  by either fallback is noted in the output. Three `task new` calls straight
  after `milestone new` were refused in the field and the fourth, seconds
  later, succeeded: the label-filtered listing lags a just-created issue, the
  same window #209 closed for `milestone new`'s own number check. The
  coordinator contract says a `task new` right after `milestone new` may take
  a moment and retries itself; SPEC's `task new` row and the introduction's
  refusal list describe the resolution. Adopts #234. (#243)

## [1.2.0] — 2026-09-05

### The M11 record
- `docs/milestones/11-housekeeping.md` — the milestone document for
  "Housekeeping": the three backlog captures adopted and closed, the README cut
  from 226 lines to 133 with the receipts moved to the home page and the
  reference links kept at source in this repository, the routing-table anchor
  renamed and the spoke's sync table and home-page gloss repaired behind it, the
  introduction linking the example rather than carrying a third copy, and both
  repositories' commit lint moved onto the organisation's shared action with the
  `Lint commit messages` check context unchanged — with the operator's tone pass
  that amended M11-R1 mid-review, and the reviewer finding the introduction still
  narrating the README it no longer describes. The ROADMAP row is added Done, and
  the boundary refresh of `README.md` and `docs/introduction.md` found no stale
  claim to fix. Docs only. (#239)

### The README is the technical entry point
- `README.md` goes from 226 lines to 133, dry and technical, written for
  whoever wants more detail than the site gives — someone running a coding
  harness, or the agent reading on their behalf: what CodeCrew is and what it
  depends on in a paragraph, one line near the top naming
  [codecrew.works](https://codecrew.works) as the marketing and introduction
  site and this page as the technical entry point, the routing-table example
  with its gloss, the install line and the first verbs with the refusal codes
  they raise, and a Read next that is a plain list of the reference
  documentation **at source in this repository** — `docs/*.md`, `SPEC.md`,
  `CONTRIBUTING.md`, `SECURITY.md`, `ROADMAP.md`, `CHANGELOG.md`, and
  `AGENTS.md` with `roles/` for an agent dispatched into the repo. "Why you'd
  want a crew", the four beats, the ladder and "The receipts" are gone: the
  home page (M8) and the docs section (M9) carry that argument, and the README
  no longer makes it. Headings: the routing-table section is renamed, so its
  anchor moves from `#2-four-seats-always-staffed` to `#the-routing-table`;
  `#start-now` and `#read-next` are unchanged; the YAML block is byte-for-byte
  what it was. `docs/introduction.md` gains a one-paragraph gloss on what the
  routing table is, with links to the README's example and the home page's, and
  its `README.md#the-receipts` link now points at the home page's receipts
  section. Docs only. Under M11-R1 (amended by the operator on #233,
  2026-09-04) and M11-R2. (#235)

### The commit lint is the org's shared action
- `.github/workflows/commitlint.yml`'s `commitlint` job calls
  `radiusred/.github/.github/actions/commitlint@main` — the composite action
  radiusred/.github publishes, carrying the organisation's commitlint config
  and its pinned `wagoid/commitlint-github-action` — after an
  `actions/checkout@v4` with `fetch-depth: 0`, the thin caller its
  CONTRIBUTING.md documents; the workflow grants `pull-requests: read`
  alongside `contents: read` as that caller does. The job id and its name,
  `Lint commit messages`, are unchanged, so the check context the org ruleset
  `require-lint` requires still matches; the `test` job is untouched.
  `commitlint.config.mjs` is deleted — the config lives inside the action.
  Under M11-R3 (#233); adopts #225 (hub half). (#236)

### The M10 record
- `docs/milestones/10-protocol-bookkeeping-from-the-field.md` — the milestone
  document for "Protocol bookkeeping from the field": the seven backlog captures
  adopted and closed, the ROADMAP row moving to the doc-synthesizer at both ends,
  `milestone new` repairing a number collision instead of refusing on it, the
  refusal that names the missing App permission, the dispatch guidance verified
  against the installed Codex CLI, the codex seats re-pinned mid-milestone, and
  the README routing table shipped as a mirror and amended into a worked example
  — with the home page's placeholder-identity variant that diverges from it by
  the operator's decision. The ROADMAP row is added Done — the first record PR to
  add one rather than flip one — and the README's milestone count is refreshed
  with it. Docs only. (#231)

### The README's routing table is an example, not a mirror
- The block under "Four seats, always staffed" stays, and its gloss now says
  what it is: this hub's table *as it stands today*, showing what a routing
  table can do — a different harness and model per seat, a human on the
  coordinator row — with the note that another project's will look different.
  `routing_table_test.go`, which failed the build unless the block matched
  `.codecrew.yml` byte for byte, is deleted; the README documents what is
  possible, not what this repo happens to run. Amends M10-R6 (#207) and
  supersedes the second decision recorded on #213. (#229)

### The codex seats are pinned to gpt-5.5
- `.codecrew.yml` pins `model: gpt-5.5` on the `reviewer` and `qa` rows,
  the model the two codex-harnessed seats run under since the operator's
  Decision on #207 (2026-09-04) moved them off `gpt-5.6-sol` for cost; the
  README's mirrored block, and the routing-table examples in SPEC §5 and
  docs/platform-interop.md, say the same. The dispatch guidance's
  reasoning-effort note now gives gpt-5.5's own default (`medium`) and the
  levels it accepts (`low`, `medium`, `high`, `xhigh`), read from the
  Codex CLI's model catalog. Under M10-R5. (#226)

### The README shows the hub's routing table
- The README's "Four seats, always staffed" beat now carries this repo's own
  `roles:` table from `.codecrew.yml`, with a gloss: each row is a seat, the
  identity that holds it, and the harness and model it is dispatched under;
  `~` is a human. GitHub cannot transclude, so the block is a copy — a test
  in the root package fails the build if it is not the file's roles section
  verbatim. Hub half of codecrew-www#18. (#213)

### task finish names the missing permission
- `task finish` refuses `NO_CHECKS_PERMISSION` — naming the App, the PR and
  the permission the installation token lacks — when GitHub answers the
  status check rollup with `Resource not accessible by integration`, instead
  of dying on the raw GraphQL error before the gate list; `--dry-run` prints
  it as the CI checks gate's line. A private repo needs `checks: read` for
  the rollup and `actions: read` for the workflow run behind each check
  suite, and the refusal names whichever is missing; an unrelated failure
  still surfaces raw. `identity new`'s permission table grants
  `actions: read` to the four seats that read checks, and docs/identities.md
  says how an App minted before the table carried either permission gains
  it — on the App's settings page, then accepted on the installation, neither
  through the API. Adopts #198. (#211)


### milestone new never reuses a milestone number
- The number is derived from the max over two listings — the label-filtered
  milestone listing and the hub's newest issues regardless of label — and
  verified after the issue is created: both listings are read again and,
  when another issue already carries the `M<n>:` prefix, the new issue is
  renumbered to the next free number, title and every `M<n>-R<k>` ID, with
  a `renumbered:` line saying so (bounded to three rounds). A repair that
  fails, or a number still taken after that, is `refused[MILESTONE_NUMBER_TAKEN]`
  naming both issues and the hand fix. Three calls seconds apart came back
  as M2 in the field because the label-filtered listing lagged the issue
  the first call had just created. The tracker seam gains `MilestoneIssues`
  (replacing `AllMilestoneTitles`), `RecentIssues` and `EditIssue`; SPEC's
  CLI table, the refusal-code list and the coordinator contract say
  milestones can be opened back to back. Adopts #195. (#209)
### Gates on milestone issues show on the board
- `status` reads the milestone issue's own labels: a `cc:needs-decision`
  raised there — a question about a requirement that no task carries — is
  marked on the milestone's line and listed under `gates raised:` beside
  the task gates as `<ref> — <title> (milestone)`, where it was hidden
  before (#200). `checkpoint` keeps accepting a milestone ref, and its
  comment and receipt now say that `status` lists the gate rather than
  that `task finish` refuses; a task keeps the task wording. The
  coordinator contract says a requirement-level gate goes on the milestone
  issue, and SPEC's `status` and `checkpoint` rows and §8 say the same.
  `status` and `checkpoint` move onto the shared context so a fake tracker
  can drive them, with tests for both. (#210)
### Dispatch guidance covers network reach, and the codex seats pin their model
- `docs/identities.md`'s "Dispatching a role session" gains a **Reachability**
  bullet: the dispatched session must reach `api.github.com`, which every
  credential step assumes; a sandboxed harness may deny network by default and
  the seat then does real work and can post none of it (#202, the reviewer pass
  on codecrew-www#7). Codex CLI is the worked example — `--sandbox
  workspace-write` denies network unless `-c sandbox_workspace_write.network_access=true`
  is passed — and the bullet says how a codex seat's model and reasoning effort
  are set at dispatch (`-m`, `-c model_reasoning_effort=<level>`), both verified
  against codex-cli 0.152.1. The hub's `.codecrew.yml` pins
  `model: gpt-5.6-sol` on the `reviewer` and `qa` rows as it already did for
  the implementer, and the routing-table examples in SPEC §5 and
  `docs/platform-interop.md` do the same; the config test asserts a `model` on
  a codex row loads. Docs, config and a test fixture only. (#212)

### The ROADMAP row belongs to the doc-synthesizer at both ends
- `milestone new` creates the tracking issue and nothing else: the local
  append to `ROADMAP.md`, the "rides in this milestone's first PR" line and
  `--dry-run`'s row are gone. The row had no PR to ride in when a milestone's
  tasks all lived in spokes — hit three times in the field — so the
  doc-synthesizer now adds it, already Done, in the record PR; the roadmap
  lists finished milestones and `status` reports the open one. The
  implementer contract drops "The ROADMAP row is yours", the doc-synthesizer's
  "Flip the ROADMAP row" becomes "Add the ROADMAP row", and SPEC §4, the CLI
  table, the first-milestone guide and the interop page say so; the README
  and CONTRIBUTING stop claiming the roadmap names the open milestone.
  Adopts #197, shape 3. (#208)

### Removed
- The ten crew badge PNGs, `assets/codecrew-{code,coord,docs,review,test}.png`
  and their `-t` variants: nothing in the repo referenced them, the App
  avatars are set by hand and the shipped copies live in codecrew-www's
  `docs/assets/images/crew/`. The logo, the mark, the social preview and
  `assets/svg/` stay. (#214)

### The M9 record
- `docs/milestones/9-the-docs-at-codecrew-works.md` — the milestone document
  for "The docs at codecrew.works": the build-time sync that gave the hub's
  documentation a web home, the introduction becoming the section index rather
  than a second README, the operator's amendment that took the milestone
  records off the marketing site and the Decision it reversed, the reviewer
  pass a sandbox stopped from posting, and the qa `not satisfied` verdict that
  produced a fix task and a strict deploy. The ROADMAP row is Done and the
  README's milestone count is refreshed with it. Docs only. (#205)

### The M8 record
- `docs/milestones/8-a-product-home-page-for-codecrew-works.md` — the
  milestone document for "A product home page for codecrew.works": the
  per-page template and the copy that stayed Markdown, the measured
  42-character rule, the images wired in and taken out again, the CSS-only
  popovers and the three defects only a render found, the drawer repair and
  why `hidden` was the mechanism, and the twenty-two changes one task issue
  absorbed. The ROADMAP row is Done and the README's milestone count is
  refreshed with it. Docs only. (#203)

### The M7 record
- `docs/milestones/7-the-coordinator-seat-and-platform-interop.md` — the
  milestone document for "The coordinator seat and platform interop": the
  M7-R4 amendment and what it rejected, the coordinator seat and the four
  verbs the run asked for, cycle 4 on `radiusred/snake` with its fold-back
  map, the announcement gate, and the clause-level statement of what cycle 4
  did not exercise of the shipped coordinator contract. The ROADMAP row is
  Done and the README's milestone count is refreshed with it. Docs only.
  (#189)

## [1.1.0] — 2026-08-31

### The scaffold is a commit
- `init` commits exactly the files it wrote — `chore: scaffold codecrew`,
  a pathspec commit, so the operator's own staged and unstaged work is
  untouched (no stash) — on the current branch, or on
  `codecrew-bootstrap` cut from the default branch when that branch
  requires pull requests (asked through `gh`; assumed when it cannot be
  asked, since a commit stranded on a protected `main` is the worse
  outcome). It never pushes, never runs `git init`, refuses a
  subdirectory (the pointer belongs at the repository root — `init` used
  to mistake one for "not a repository"), leaves a detached HEAD
  uncommitted with the command to run, and a rerun that writes nothing
  commits nothing.
  In a fresh repository the scaffold is the root commit and the last
  commit before the protocol starts; behind a ruleset the scaffold PR
  remains the one merge the operator does by hand — the pre-milestone
  gate — and delete-on-merge cleans the branch (#164 findings 51, 68;
  #172, #183)

### The ladder's last rung: hosting a crew on an orchestration platform
- `docs/platform-interop.md` — the page SPEC §9 pointed at, written from the
  orchestrator run's sixty-eight findings (#119 cycles 1–3, #164 cycle 4) and
  nothing else: the separation of concerns (the platform keeps dispatch and
  discussion, CodeCrew owns the record and routing); the coordinator seat,
  its permission set, and why it is its own agent rather than the platform's
  lead; mapping agents to roles by the routing table, with `roles show` as
  the bundle and `roles/<role>.local.md` as the platform overlay; credential
  injection and the 401 reflex; the three wake kinds and the one-wake-path
  rule; an eleven-row onboarding checklist in setup order; the per-cycle cost
  tables reproduced as recorded; the Paperclip recipe as the worked example,
  ids as placeholders; and the seams still open, named as gaps. Linked as the
  last rung from the introduction, the quickstart's ladder, the README and
  SPEC §9. (M7-R7, #54, #182)

### An App's webhook signs for its platform
- `identity webhook <slug> [--show] [--url U] [--secret S | --rotate-secret]`
  works an App's hook under its own key: prints the URL, content type,
  whether a secret is set and the subscribed events; sets the receiver's
  URL and secret (nothing stored, nothing printed); rotates the secret
  and prints it once. Two things stay on the settings page, said rather
  than pretended: an App minted without a webhook has no hook
  configuration and GitHub's API cannot create one — `NO_WEBHOOK`, the
  twenty-ninth code, names the page where it is activated by hand — and
  event subscriptions are readable but not settable after creation.
- `identity new --with-webhook` now subscribes `pull_request` and
  `pull_request_review` — the transitions a platform routes to seats —
  instead of 1.0's five (`issues`, `issue_comment`, `check_suite` were
  wakes for nothing on a platform: #119, #164 findings 46, 53); `--events`
  names others, validated against the role's permissions, and
  `--webhook-secret S` sets the receiver's secret as soon as the App
  exists — before it is installed anywhere, which is the only way
  repository events reach it, so the creation ping (signed with GitHub's
  generated secret, rejected by the receiver, harmless) is the only
  delivery that precedes it. identities.md gains "The receiver side": one App hook covers
  every repository its installation sees — no repository hooks — the
  events per seat, what a receiver does, and the Paperclip routine as
  the worked example. (M7-R3, #157, #180)

### Dry runs
- `milestone new --dry-run` prints the number the milestone would get, its
  title, the requirement IDs it would number and the ROADMAP row, and
  creates nothing — requirement prose can be written knowing the number
  (a closed duplicate still counts toward it; #119 finding 45).
  `task finish --dry-run` and `milestone close --dry-run` evaluate exactly
  the gates the live verb would, in order, print each as ok, refused with
  its code, not reached or not applicable, then the actions a clean pass
  takes — the comments it would post, the merge and the head it would
  delete; every branch the sweep would delete or keep and why, and the
  closing comment — writing nothing and exiting with the first refusal's
  code. One code path builds the plan for both modes, so the preview
  cannot disagree with the run. (M7-R5, #133, #178)

### A seat finishes only its own task
- `task finish` refuses `NOT_OWNER` — the twenty-eighth code — when the
  caller is not the seat that started the task, read from the
  `**Started by**` record `task start` now posts on every start (accepted
  only from the login it names; the assignee is the fallback for tasks
  that predate it): the same login with the `[bot]` suffix ignored, or the same
  routed seat — a team-held role is any member. Handover is `task start`
  again by the new seat (latest record wins; the path when the starter has
  left). The operator's own auth is not
  exempt; `--bypass` is the recorded override, an operator's act as it
  already was (`CREW_BYPASS` for a crew identity), and the PR comment
  names the owner overridden. A task with no start record is not gated.
  The contracts say so; SPEC §6 and §8 list the gate. Cycle 4's
  implementer merged the doc-synthesizer's document because the
  coordinator's table named a fixed seat (#164 finding 58). (#165, #175)

### The scaffold asks what is local
- `init` writes a blank `roles/<role>.local.md` beside every contract —
  one comment saying what the file is (the project's extension, loaded
  after the contract, append-only, composed by `roles show`) with two
  upstream links: the new `docs/extensions.md` examples page and SPEC §7.
  The mechanism is made visible at onboarding the way the routing table
  is; the binary ships no opinion about what goes in it, and the examples
  change without touching anyone's scaffold. A comments-only extension
  composes to nothing, so `roles show` prints the bare contract until the
  project writes something. Rerunning `init` in an existing hub adds the
  blanks and nothing else. The teardown section lists them. Decided at
  the M7-R4 amendment (#163). (M7-R4, #159, #173)
- Three wordings from the orchestrator run (#158): the milestone's ROADMAP
  row rides in the milestone's first PR (the implementer's) and the
  document PR flips it; every seat contract says *landed means done* —
  hand back the way your platform wakes the coordinator, never park
  yourself until its next verb; `<milestone number>` replaces `<n>` in
  the qa and coordinator contracts, identities.md and the usage text.
- `milestone evidence` reads a URL as ending at the first character that
  cannot be in one — a prose ellipsis, quotes, a backtick, anything
  outside ASCII — trims trailing punctuation, and keeps a closing
  parenthesis only when the URL opened it (#138).

### The mint is a verb
- `identity token [<slug>] [--installation <id>]` mints an installation
  token in Go: the App id and private key from the environment under the
  names platforms bind (`GITHUB_APP_ID`/`GITHUB_CLIENT_ID`,
  `GITHUB_PRIVATE_KEY`/`GITHUB_PEM`, PEM text or a path), else the
  `~/.config/codecrew/` key and stub for the slug; the installation is
  discovered from the App itself — a hinted id is used only when the App
  can see it, a stale one is reported and overridden (#119 finding 35).
  The token alone on stdout, a receipt on stderr, nothing written to
  `gh`'s config. Four refusal codes, the twenty-fourth to twenty-seventh:
  `NO_CREDENTIALS`, `BAD_CREDENTIALS`, `NO_INSTALLATION`,
  `INSTALLATION_AMBIGUOUS`. The contracts name it as the first act and the
  401 recovery — no seat writes an RS256 helper of its own again (#119
  findings 2, 10, 12; #164 findings 56, 67) — and `scripts/codecrew-token`
  is a one-line wrapper around it. (M7-R2, #132, #170)

### The coordinator is a seat
- `roles/coordinator.md` ships in the binary and composes like the crew's
  four: `roles show coordinator` (with `roles/coordinator.local.md`),
  `roles diff`, the drift report, and `init`, whose scaffolded routing
  table now declares `coordinator: { identity: ~ }` as its fifth row.
  Unrouted the seat is the operator, as it always was; a 1.0 table without
  the row still answers `role coordinator` with `~`. `identity new
  coordinator` mints the App with the set #119 finding 16 specified —
  contents: read, issues: write, pull requests: read, metadata — never
  contents: write. The contract states what the orchestrator run taught
  the coordination layer (#119, #164): open milestones with
  `--requirement` and tasks with plans, dispatch by the routing table, own
  the review loop in both directions with the task's owner finishing it,
  raise gates with `checkpoint` (on the scaffold PR before a milestone
  exists), one wake path per transition with a per-seat table, re-read
  state at the act, execution events one-shot, dispatch on the platform
  and cite on GitHub, never the milestone number in requirement prose.
  SPEC §5, §7 and §9 and identities.md name the seat. (M7-R1, #168)

### The M6 record
- `docs/milestones/6-polish-and-1-0.md` — the milestone document for
  "Polish and 1.0": the protocol-version gate, the four releases and the
  CHANGELOG discipline, the branding requirement amended at a gate, the
  orchestrator run and its fold-backs, and the requirement-outcomes table.
  The ROADMAP row is Done; the introduction's shipped release and the
  README's milestone count are refreshed with it. Docs only. (#161)

### The orchestrator rung has been run
- The README, the quickstart's ladder and SPEC §9 say so, with the
  receipt: a Paperclip company drove three milestones on
  `radiusred/numberguess`, the third on the App's webhook events with one
  gate and no other operator touch on the workflow; the fifty findings and
  their fold-backs are the
  log on #119, the interop doc written from them is #54.
- SPEC §5 and identities.md name the credentials the way platforms bind
  them — `GITHUB_APP_ID`/`GITHUB_CLIENT_ID`, `GITHUB_PRIVATE_KEY`/
  `GITHUB_PEM` — and say the installation is discovered from the App, a
  supplied id being a hint at most (#119 findings 12 and 35). Docs only;
  the verb that does the resolving is #132.

## [1.0.3] — 2026-08-28

The orchestrator run's fold-backs (#119): four PRs, one release.

### The floor is a refusal, not a stack trace
- Every verb that reads `.codecrew.yml` checks the installed `gh` once and
  refuses `GH_TOO_OLD` below 2.50.0 — the release that added
  `gh pr checks --json`, which `task finish` and the close's branch sweep
  read. The crew's container carried a distribution-packaged 2.46: the
  gate failed inside `gh`, the sweep silently skipped, and the agent found
  the floor by the failure (#119 findings 21 and 30; #149). The
  twenty-third refusal code; an unparseable `gh --version` proceeds with
  a note.

### The qa seat earns its keep
- `roles/qa.md` asks for judgment, not a rerun: green tests on merged
  `main` are the floor; for each requirement the verdict says what the
  shipped suite proves and what it assumes (a gap is a finding even when
  the behaviour is right), and cites at least one probe the suite does not
  enumerate — order a hairbrush. A verdict with no findings says what was
  tried that failed to break it. From the operator's read of the
  orchestrator run's QA leg, which ran the implementer's cases with
  different hands and found nothing (#119 finding 37).

### The verb takes requirements
- `milestone new --requirement TEXT` (repeatable) writes each requirement
  as a bold-ID line under `## Requirements`, numbered `M<n>-R1`, `R2`, …
  in the order given, and prints the IDs it counted. Both milestones the
  orchestrator opened had their IDs under Goal, because `--goal` was the
  only text input the verb offered — the shape #144's `NO_REQUIREMENTS`
  refuses at close (#147; #119 findings 19a, 28, 32). Text that brings
  its own ID is refused. A title whose `M<k>` prefix disagrees with the
  number the CLI derives is refused instead of doubled (numberguess #11,
  "M3: M2 — …", closed as a duplicate); one that agrees is stripped.

### The contracts say what runs
- Every command the contracts, the `AGENTS.md` scaffold and the CLI's own
  output name is written `gh codecrew …` — the installed form. The qa
  contract's first act was `codecrew milestone evidence`, and a dispatched
  qa agent ran it literally into `command not found`, twice (#146, #119
  finding 31). SPEC keeps the bare name for the protocol's verbs and says
  so. A test scans the embedded contracts, the scaffold, `init`'s next
  steps and the usage text for the bare form.
- The implementer contract carries the identity reflex the orchestrator
  run showed was missing: mint first, per session, as `GH_TOKEN` only; a
  401 means mint again, never escalate first; commit as the App's bot
  user; the env-var names platforms actually inject. Also: no task issue
  means stop and ask for one, and a decision that hands an obligation to
  another seat is not the doer's (#119, findings 6, 9, 10, 12–14, 22).
- The qa contract says why `contents: read` is deliberate; the reviewer
  contract says to post with the token on the command line and confirm
  the review's author; the doc-synthesizer delivers the milestone document
  as a task, and `DOC_MISSING`'s detail names that path instead of "merge
  its PR" (#119, findings 14 and 27).
- The dispatch recipe's identity check works under an installation token:
  the stub's App ID against `gh api /apps/<slug>`, never `GET /app`
  (#139). `identities.md` also tells platforms to give each agent its own
  `GH_CONFIG_DIR`, that a crew App's permission set cannot create a
  repository (no `Administration: write`), and that a protected default
  branch makes the scaffold the first PR — which `init`'s
  next step and the quickstart now say too (#119, findings 3, 4, 22).
- The prerequisites state the `gh` floor: 2.50.0, for `gh pr checks
  --json`, which `task finish` and the close's sweep read (#119, findings
  21 and 30; the in-CLI check is #149).

## [1.0.2] — 2026-08-28

### The close verifies something
- `milestone close` refuses `NO_REQUIREMENTS` when the milestone's
  `## Requirements` section yields no bold IDs — previously the verdict
  gate iterated zero requirements and passed vacuously (the orchestrator
  run closed a milestone over a "not satisfied" verdict this way, #119
  finding 28). `milestone new`, `status` and `milestone evidence` say so
  first; the template says IDs under Goal or Gates do not count. (#144)

## [1.0.1] — 2026-08-27

### Launch readiness
- `init` also writes `CLAUDE.md`, whose first line imports `AGENTS.md`:
  Claude Code loads `CLAUDE.md` and never `AGENTS.md`, so a fresh scaffold
  was invisible to the harness most adopters reach for — `gh codecrew init`
  then `claude` started blind. Found while assessing the README brief
  (#140). Idempotent like the rest of the scaffold; spokes are unchanged.
  (#141, PR #142)
- The README leads with the four-line start — install, `init`, start your
  agent, "Let's build this project!" — and says who does what: the agent
  runs the verbs, the operator answers the gates. (#140)

## [1.0.0] — 2026-08-27

The first stable release of the `gh` extension and of the protocol it
implements: SPEC 1.0. Everything below merged through the protocol — a
task, a plan, a PR, the reviewer seat's approval, `task finish` — and is
recorded on the linked issues.

### The protocol has a version, and the CLI checks it
- `codecrew version` prints both: `v1.0.0 (protocol 1.0)`. The pointer's
  `codecrew:` field is checked by every verb that reads it — another
  protocol major refuses `PROTOCOL_MISMATCH`; `"0.1"` (the pre-1.0 form of
  these same conventions) and a missing field proceed with a note. `init`
  scaffolds `codecrew: "1.0"`. Decided at a recorded gate. (#114, PR #127)
- SPEC is "Version 1.0" — no longer draft — and §10 states what 1.0
  promises (below).

### Contracts extend without forking
- `roles/<role>.local.md` — a project's own instructions for a role,
  loaded after the contract: hub contract, hub extension, spoke extension.
  `roles show <role>` prints the composition a dispatched session loads;
  `status`'s drift report never sees extensions. The first extension is
  this hub's editorial voice for outward-facing writing. (#122, PR #123)

### The record gathers completely
- `milestone close` gathers one record per labelled paragraph: qualified
  labels (`**Decision (…):**`) are captured verbatim, a record written
  after other text in the same comment is found, CRLF comments are
  handled, and each task's PRs are listed as summary pointers. Proven on
  the real M5 comment corpus, committed as a regression test: 3 records
  gathered before, 7 after. PR bodies are never gathered (SPEC §4).
  (#113, PR #126)

### A close leaves the repo clean
- `task finish` deletes the head branch it merged. `milestone close`
  sweeps the tasks' branches after every gate has passed — deleting only
  a branch whose PR merged and still sits at the merged commit, or one
  with no open PR and nothing beyond the default branch; never a fork's
  head or the default branch; reporting everything else. `status` notes
  when the repo does not delete branches on merge. (#129, PR #130)

### Launch readiness
- A scaffold that stands alone: every reference `init` writes resolves
  from an adopter's repo (upstream URLs; the token script installs with one
  line). `--help` exits 0 on every verb and is resolved before any verb
  runs. SPEC promises only what ships: no PR-body deviation check; github.com
  only (GitHub Enterprise Server is a non-goal for now). The quickstart
  names pull-request CI as a prerequisite. CONTRIBUTING, SECURITY and a
  teardown inventory. (#131, PR #135)

### Docs and branding
- A landing-page README in the house voice, with four illustrations
  (#111, PR #124); the former README is `docs/introduction.md` — the map,
  what exists, and the catalogue of all twenty-one refusal codes by verb
  (#112, PR #125); the CodeCrew logo and a mark adopters may use for their
  own crew Apps (#110, PR #121); the Copilot coexistence statement (#104,
  PR #105); the M5 milestone document (#106, PR #107).

### What 1.0 promises
Within a major release series of the CLI: verb names and their flags are
additive — nothing is renamed or removed; a refusal code's meaning is
stable — codes may be added in a minor, never repurposed, removed only in
a major; the `refused[CODE]: detail` line and the `version` output are
stable shapes, other human-facing text is not; pointer fields are
additive; the embedded role contracts may change in a minor, with the
drift report and `roles diff` as the mechanism. A protocol change that
invalidates existing pointers or recorded comments is a protocol major,
and the CLI that implements it refuses the old pointer.

[Unreleased]: https://github.com/radiusred/gh-codecrew/compare/v2.2.0...HEAD
[2.2.0]: https://github.com/radiusred/gh-codecrew/compare/v2.1.1...v2.2.0
[2.1.1]: https://github.com/radiusred/gh-codecrew/compare/v2.1.0...v2.1.1
[2.1.0]: https://github.com/radiusred/gh-codecrew/compare/v2.0.2...v2.1.0
[2.0.2]: https://github.com/radiusred/gh-codecrew/compare/v2.0.1...v2.0.2
[2.0.1]: https://github.com/radiusred/gh-codecrew/compare/v2.0.0...v2.0.1
[2.0.0]: https://github.com/radiusred/gh-codecrew/compare/v1.2.0...v2.0.0
[1.2.0]: https://github.com/radiusred/gh-codecrew/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/radiusred/gh-codecrew/compare/v1.0.3...v1.1.0
[1.0.3]: https://github.com/radiusred/gh-codecrew/compare/v1.0.2...v1.0.3
[1.0.2]: https://github.com/radiusred/gh-codecrew/compare/v1.0.1...v1.0.2
[1.0.1]: https://github.com/radiusred/gh-codecrew/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/radiusred/gh-codecrew/compare/v0.5.0...v1.0.0
