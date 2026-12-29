# Version control facts, whatever the host

Status: **built December 29, 2026** in protocol 5.0. [ADR 0049](../adr/0049-a-forge-is-an-implementation-detail.md)
records the decision, and [Seams](../architecture/seams.md#forge) the result.
muxsy must not fit itself to Git and GitHub. This says what every version
control system has, how the core stays clear of any one of them, and where
people see it.

## What every system has

| Fact | Means | Git and GitHub | Others |
|---|---|---|---|
| **Line** | what this checkout's work is on | branch | jj bookmark, hg bookmark |
| **Base** | what it will join | the PR's base, else the default branch | trunk |
| **Uncommitted** | edits not yet recorded | dirty files | jj has none: the working copy is a commit |
| **Ahead / behind** | recorded work the other side lacks | commits against upstream and base | the same |
| **Review** | where others read it, with an id, title and link | pull request | GitLab merge request, Gerrit change |
| **Review state** | draft, open, merged or closed | the same | the same |
| **Verdict** | none yet, needed, approved, changes requested | review decision | approvals, votes |
| **Checks** | none, pending, passing or failing | combined status | pipelines, builds |
| **Stack** | position in a chain of reviews | base-to-head chain | the same |

**Line**, **Base**, **Uncommitted** and **Ahead / behind** need no forge at
all, and the page shows only the first. They are the useful gap: today nothing
says a session has work that exists only on this machine. On December 29, 2026,
11 of 21 open checkouts on the author's Mac did: 7 had uncommitted edits and 4
had commits that were not pushed.

Rules:

- The daemon sends these words. An adapter translates its forge's, and leaves
  out what its forge does not have; a client hides a missing fact and never
  guesses it.
- The review's own label comes from the adapter (`#4123`, `!88`), and so does
  what to call it (**pull request**, **merge request**).
- Nothing in `web/` or the picker names a forge, held by a test as
  `internal/vcs/git/boundary_test.go` holds Git.

## Keeping Git and GitHub out of the core

Git and GitHub are the first implementations, not the model. The core, the API
and every client know a **line**, a **base** and a **review**. Two seams stand
behind them, each shaped as `mux.Backend` is: a small interface and optional
groups an implementation may have.

```text
page · picker · CLI · MCP      draw a Review: label, noun, state, checks
          api                  the same words, no forge's
  daemon · worktrees · enrich  ask vcs.VCS and forge.Forge
 ─────────────────────────────────────────────── only main wires these
   vcs/git                forge/github
```

### Where they showed through

Running Git was contained, and a test kept it so. GitHub was not:

| Where | What leaked | Became |
|---|---|---|
| `metadata`, `enrich/pullrequest`, `daemon/wire.go` | import `internal/github` and store its `PullRequest` | store `forge.Review` |
| `gitidentity` | reads `refs/pull/N/head`, GitHub's own ref, and `owner:branch` | the forge reads its own refs, from the line's upstream as `vcs/git` reports it |
| `gitidentity.RepositoryPath` | drops the server's name, so `gitlab.com/acme/app` and `github.com/acme/app` are one repository, and GitHub is asked about both | each forge says whether a remote is its own; with none, there is no review |
| `worktrees/source.go` | parses `github.com` URLs and checks the origin | `Forge.Parse` |
| `vcs.PullRequest`, `StartPullRequest`, `Source.PullRequest` | a forge's word inside the version control seam | `vcs.Head`: the line and remote to fetch, which a forge works out |
| `vcs.State.UpstreamRef` | Git's ref names, read outside `vcs/git` | the upstream's line, and an opaque ref only the forge reads |
| `comparison.Forge`, `worktrees.Forge`, `github.PullRequestFinder` | three interfaces for one thing | groups of one `forge.Forge` |
| `host/command_host.go` | builds `git.New` itself | takes a `vcs.VCS` |
| `api`, picker, `web`, CLI, MCP | `pull_request`, `--pr`, **Published PR** | `review`, `--review`, **Published**, with the forge's noun for display |

### The seam

`internal/forge` holds the types and no implementation:

```go
// Review is where others read a line's work, in words any forge has.
type Review struct {
    ID, Label, Noun string // "4123", "#4123", "pull request"
    Title, URL      string
    State           State   // draft, open, merged, closed
    Verdict         Verdict // none, needed, approved, changes requested
    Checks          Checks  // none, pending, passing, failing
    Failing         []string
    Comments        int     // open ones; none when the forge cannot say
    Stack           *Stack
    Head            string  // the version it publishes
}

type Forge interface {
    Owns(remote string) bool
    OfLine(ctx context.Context, line vcs.State) (Review, error)
}
```

Optional groups: `Parser` (a review a person typed or pasted), `Heads` (what to
fetch to check one out) and `Comparer` (what to compare). A client hides what
an implementation lacks. An ID is text, since not every forge numbers its
reviews. `main` lists the implementations and the first that owns the remote
answers. That list is the whole registry, as ADR 0015 decided.

### What keeps it true

- **A boundary test** fails when Go code outside `forge/github` and `vcs/git`, or
  anything in `web/` and the picker, says GitHub, `gh`, pull request or `refs/`.
  No file is excused.
- **`forgetest.Contract`** is run by every forge, as `muxtest.Contract` is by
  every multiplexer.
- **A second forge in the tests**, whose reviews are `!88` **merge requests** and
  which cannot count comments. The end-to-end tests of the chip run once per
  forge, so a GitHub assumption fails in the suite rather than in front of
  someone.

## Where it shows

One chip, always in the same place, in place of the loose facts. It is never
cut short: the project and branch give way first.

```text
wide    ◉ ✳ fix-retries   finished · 4m · monorepo · fix-retries     [ #4123 ✓ ± ↑2 ]
phone   ◉ ✳ fix-retries
        finished · 4m · monorepo · f…                                [ #4123 ✓ ± ↑2 ]
no review                                                            [ ↑2 · 3 edits ]
```

Choosing the chip opens a panel, a popover on a desktop and a sheet on a phone:

```text
┌ fix-retries → main ───────────────────────────┐
│ On this machine   3 files edited              │
│                   2 commits not pushed        │
│ Behind main       14 commits                  │
│                                               │
│ #4123 Retry a failed payment            open  │
│ ✓ Checks passing                              │
│ ± Changes requested                           │
│ 2 of 3 in its stack        ← #4122   #4124 →  │
│                                               │
│ [ Review changes ]     [ Open pull request ↗ ]│
└───────────────────────────────────────────────┘
```

List rows keep today's marks. Once a session's agent stops, its row also marks
work that is only on this machine. An agent at work always has edits, and marking
every such row would mark half the list.
The picker shows the same facts in its preview, and `o` still opens the review.
Changes calls its comparisons **Uncommitted**, **Published** and **Everything**.

## What stays GitHub's

| GitHub has | Proposal |
|---|---|
| Review threads, replies, resolving | Not in the core. An agent handles them today, and a plugin can show them |
| Reruns and logs of checks | Link out from the panel. The core shows the combined state and names what failed |
| Requesting reviewers, labels, merging, the merge queue | Not in muxsy: they change shared state, which an agent does when asked |
| Starting a session from a pull request | Stays, named by the adapter: **Pull request** on GitHub |
| Reviewing a pull request without a checkout | Being built separately as **Guide** and **Annotated diff**; it needs a forge that serves a comparison, so the adapter says whether it can |

## Order of work

1. **The seam, with nothing new to see.** `internal/forge`, `forge/github` from
   `github/ghcli`, `Review` in place of `PullRequest` through the daemon, and the
   three guards. Fixes the lookup of another server's repository.
2. **The facts.** `review`, `base`, `uncommitted`, `ahead` and `behind` in the API,
   under `metadata`. Counting commits takes milliseconds. `git status` takes
   about a second in a large repository, so `uncommitted` is read when an
   agent's turn ends and when a session is opened, not for every session on
   every refresh. A repository with no remote has nothing to push to, and its
   commits are not marked.
3. **What people see.** The chip and its panel, the row mark once an agent stops,
   an **Only on this machine** filter, and the same facts in the picker's preview.
4. **The words.** Changes, New session, CLI and MCP say review, and
   `pull_request` leaves the API.

A second real forge is not part of this.

## Agreed

- The chip in the header, over a view inside **Changes** or a row of its own.
- Rows mark work only on this machine once the agent stops.
- The core names the check that failed and counts open review comments, each with
  a button that asks the agent to deal with it.
- Reading and answering review comments is left out. Merging, the merge queue,
  reviewers and labels are the agent's.
- Git and GitHub are implementation details, and no core code depends on them.
