# Native web plugins are trusted code; Session widgets are documents

Files and Changes need the same shared React state and daemon connection
as the rest of the page, so the serving host can publish native plugins
through the same registry. Write access to its watched directory grants
paired-browser authority; a manifest is a compatibility check, not a
sandbox. Agents can instead supply HTML in an isolated Session widget:
the owning daemon holds its data and state, and only a person can turn a
proposed reply into a Send.

A failed build leaves the last selection intact. Rollback changes the
selection without rewriting the source or requiring approval for every
edit. Safe mode bypasses native additions because trusted code can break
the page that would otherwise be needed to recover.

**Amended December 30, 2026: agents publish plugins.** An agent may write a
plugin into the watched directory, start one with `plugin_new`, and read its
builds and what they hit in a browser with `plugin_list`. This grants nothing
new: an agent with its user's rights could already write there
([ADR 0013](0013-agents-have-the-users-rights.md)), as Pi Roam's and bb's
agents write theirs. What it changes is that the path is guided and observed.
Selecting a build stays with a local person. Rollback, disable and safe mode
are how they undo what an agent published, so no agent may call them.
