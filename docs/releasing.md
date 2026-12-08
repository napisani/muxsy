# Releasing Muxsy

The monorepo is the source of truth. The shared **Publish public repos**
workflow mirrors `pub/muxsy/` to [`napisani/muxsy`](https://github.com/napisani/muxsy)
on Tuesdays and Fridays at 09:23 UTC, or when run manually on `main`.
It updates public `main`; it does not create tags or releases.

1. Before the first sync, grant the monorepo's `GIT_SYNC_PAT` write access
   to the mirror and enable [private vulnerability reporting](../SECURITY.md)
   in the public repo's settings. Review the exported tree and the bundled
   third-party notices, screenshots, and fixtures before publishing it.
2. From the monorepo, run `make check FILTER=muxsy`, `make lint FILTER=muxsy`,
   and `make test-e2e FILTER=muxsy`. Run **Check muxsy** for the Linux and
   macOS CI checks before choosing a release commit.
3. After the sync, verify the public commit's sync message points to the
   intended monorepo commit. Tag that **public** commit (for example,
   `v0.1.0-alpha.1`). Run **Check muxsy** again with `public_ref` set to the
   tag. Its public-install job clones anonymously, builds from source and
   installs the same commit from GitHub as a Nix profile, then runs both
   binaries against a fresh tmux session.
4. Announce the tag only after the public install check passes. Mention
   tested platforms, known limitations, and any state migration or
   re-pairing steps. If a fix is needed, patch in the monorepo, sync, and
   cut a new tag rather than moving the old one.
