# A review host is an implementation detail

muxsy knows a **line**, a **base** and a **review**, and no more about where
work is reviewed. `internal/forge` holds those words and the `Forge` interface;
`internal/forge/github` is the only implementation, and only `cmd/muxsy` lists
it. A forge says which remotes it hosts and finds a line's review. Reading a
review a person names, checking one out and comparing one are optional groups,
as `mux.Backend`'s are. A review's ID is text, and its label (`#42`) and noun
(**pull request**) come from its forge.

GitHub had spread through the metadata cache, the API and both clients. The
cost was more than wording: repositories were compared by owner and name alone,
so `gitlab.com/acme/app` showed the pull requests of `github.com/acme/app`.

Tests hold the line: one fails when code outside the package names GitHub,
`forgetest.Contract` holds every forge to the same rules, and the end-to-end
suite's muxsy has a second forge whose reviews are `!88` merge requests.

The API says `review` in place of `pull_request`, which makes it protocol 5.

Rejected:
- Mapping to the old `pull_request` shape at the API: every client would have
  gone on assuming GitHub.
- A forge plugin registry: `main` listing them is enough
  ([ADR 0015](0015-muxsy-owns-worktrees.md)).
- Guessing the forge from an unknown remote: no review is better than another
  repository's.
