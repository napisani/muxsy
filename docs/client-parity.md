# Bundled client parity

Compare what the person can accomplish, not the keys they press. Opening a session in a browser navigates that tab; it must not switch somebody else's attached terminal. Host policy applies on either path. `muxsy tui` opens Sessions; `muxsy tui inbox`, `automations` and `create` open those views directly, like the browser's Inbox, Automations and New routes.

The test names below omit `Test`. **P** = [picker PTY tests](../e2e/picker/picker_test.go); **S** = [browser Sessions](../e2e/web/sessions_test.go); **A** = [browser agent and automation workflows](../e2e/web/agents_test.go); **C** = [browser creation](../e2e/web/create_test.go). “Gap” means missing UI test evidence, not missing daemon support.

| Person's task | TUI path and evidence | Browser path and evidence |
|---|---|---|
| Find and open a session | Fuzzy search → Enter; P `ThePickerSwitchesTheClientToTheChosenSession` | Search sessions → session link; S `TheFilterNarrowsTheSessionsAndOneOpens` |
| Open a particular window | Expand session → Enter; P `AWindowRowSwitchesToThatWindow` | Expand session → window link; S `AWindowRowOpensThatWindow` |
| Removed category | P `RemovedCategoryKeepsItsSessions` | S same test; live removal, stored name in Uncategorized, restoration |
| Change category | `m` → category; P `ASessionMovesToAnotherCategoryAndItsTab` | Session → Category; S same test |
| Remember sort and category | `s`, category tabs; P `TheSortOrderAndTabAreRememberedForTheNextLaunch` | Session view options → Sort by, tabs; S same test |
| See a session alert | Session row; P `ASessionsAlertShowsInThePicker` | Session row; S `ASessionsAlertShowsOnThePage` |
| Refresh project and review metadata across sessions | `M` and updates from another client; P `RefreshingAndOpeningTheSelectedReview` | Session view options or Inbox actions → Refresh all session metadata; S same test |
| See the review and work only on this machine | Row and preview; [work test](../e2e/picker/work_test.go) `TheRowAndPreviewShowTheReviewAndTheWorkOnlyHere`. Asking the agent to fix checks is a reply typed with `r` | The header's chip, and **Only on this machine** under Filter and group; [work test](../e2e/web/work_test.go) `TheChipShowsTheReviewAndTheWorkOnlyHere`. Both read `present/testdata/work.json`, and both tests run on GitHub and on a host that is not |
| Open the review | `o` opens the selected URL in the browser; P `RefreshingAndOpeningTheSelectedReview` | The review link in the header; S same test checks the URL without contacting GitHub |
| Recover a failed managed agent | Sessions → `u` → retry, open shell or dismiss; [`CreateRecoversAnUnsentPrompt`](../e2e/picker/recovery_test.go) | Session → same actions; C `WebRecoversAnUnsentPrompt`. Both offer a separate retry with the first prompt only for proven non-delivery. |
| Resume a stopped agent | Sessions → `u` → optionally use Tab to enter model and effort → resume the agent; [`UResumesASessionsStoppedAgentOnItsConversation`](../e2e/picker/resume_test.go) for each agent program | Inbox → Stopped agents → optional model and effort → Resume, or a session's Stopped here; [`AStoppedAgentResumesFromTheInbox`](../e2e/web/resume_test.go). Both start a new run on the same conversation and check the requested overrides in the launched program’s arguments. |
| Inspect native resource samples | Preview, below turn activity | Status line → Agent details; A `OpeningASessionAcknowledgesOnlyItsDisplayedResult` |
| See turn timing and activity | Preview; P `ThePreviewShowsAnAgentsLabels` | Status line → Agent details; A `OpeningASessionAcknowledgesOnlyItsDisplayedResult`, mobile `NarrowPhoneKeepsDetailNamesAndActionsReadable` |
| See the last reported model and effort | Preview title; P `ThePreviewShowsAnAgentsLabels` | Selected agent header; A `OpeningASessionAcknowledgesOnlyItsDisplayedResult` switches between two agents with different selections |
| See who started an agent and its labels | Preview title, after the agent's state; P `ThePreviewShowsAnAgentsLabels` | Agent panel under its state, and Stopped agents rows; [`TheAgentPanelAndStoppedListShowAnAgentsLabels`](../e2e/web/resume_test.go). Both read the shared `present/testdata/origin.json` rule. Filtering by initiator is CLI and MCP only |
| See another pane of a split window | Switch to the session; tmux's own pane keys choose the pane | Session → Panes; S `APaneBesideAnAgentOpensFromTheSessionsPanel`, without changing tmux's selected pane |
| Remove a session | `x`, confirm; P `RemovingASessionKillsIt`, `ARemovalInitLuaRefusesShowsItsReason` | Remove…, confirm; S same two tests |
| Restore missing sessions | `U` on a host, local if no row; P `PickerRestoresTheLostSession`, `RestoreFromThePickerReportsWhenNothingIsPinned` | Settings → Restore workspace → host; S `BrowserRestoresTheLostSessionWithoutASessionRow`, `RestoreIsReachableWithoutASessionRow`. Both clients rebuild a session lost in a tmux restart; [restore E2Es](../e2e/restore/restore_test.go) check layout and program fidelity |
| Create an empty session | `c` or `tui create`, home + name; P `CreatingASessionInTheHomeDirectorySwitchesToIt`, `TUIOpensTheRequestedViewWithoutCreatingASession` | New → home + name; C `CreatingASessionInTheHomeDirectoryOpensIt` |
| Open a repo | Create → repo; P `CreatingASessionInARepoRootNamesItAfterTheRepo` | New → Where; C same test |
| Create a worktree | Create → New worktree; P `CreatingASessionInANewWorktreeMakesTheWorktree` | New → New worktree; C same test |
| Start from a named branch | Create → Branch; P `NewFromBranchSwitchesToASessionInTheExistingCheckout` | New → Start from Branch; C `MobileNewFromABranchMakesAnIndependentWorktree` |
| Start from a PR | Create → Pull request; P `PickerShowsForkReviewInstructionsBeforeSwitching` | New → Start from Pull request; C `BrowserShowsHowToSetUpAForkPullRequest` checks the instructions for the created checkout |
| Choose the host to create on | Create → host; [hosts E2E](../e2e/hosts/hosts_test.go) `ThePickerCreatesASessionOnAnotherHostAndSwitchesToIt` | New → Host; C `BrowserCreatesOnlyOnTheSelectedHost` verifies the remote session exists and no local session was created |
| Start an agent with a prompt | Create → Prompt; P `APromptStartsTheDefaultAgentInTheNewSession` | New → Prompt; C same test. Both tests read Pi's actual launch arguments for the selected non-default model and effort |
| Copy the last reply | `y`; [copy test](../e2e/picker/copy_test.go) `TheLastReplyIsCopied` | Text → Copy reply; [chat test](../e2e/web/chat_test.go) `TheLastReplyIsCopiedAsMarkdown`, also over plain HTTP |
| Fork an agent | `F` → fork form with optional model and effort; [picker skills E2E](../e2e/picker/skills_test.go) submits the fork, switches to the copy and checks its first reply without changing the original's last reply | Session actions → Fork with optional model and effort; C `ForkingAnAgentOpensTheCopy`. Both tests check the launched program’s arguments. |
| Complete a skill name | `/` plus any part of the name in New, Reply or Fork; [picker skills E2E](../e2e/picker/skills_test.go) | Prompt suggestions; [browser skills E2Es](../e2e/web/skills_test.go) |
| See running agent status | Session rows; P `ThePickerShowsItsSessionsAgentsAsTheyWork` | Session rows; A `ThePageShowsItsSessionsAgentsAsTheyWork` |
| Inspect a pane or the conversation | Preview, `t` for text, with the latest ten turns and their steps as one line; P `ThePreviewShowsTheTerminalOrTheAgentsReply` | Agent → Terminal / Text, where steps unfold and older turns load; A `TheTerminalAndTextViewsShowTheAgent`, [chat test](../e2e/web/chat_test.go) `EveryAgentsConversationIsShown` |
| Send a reply | `r`, Enter; P `AReplyFromThePickerReachesTheAgent` and the [Inbox reply ending in a skill](../e2e/picker/skills_test.go) | Reply → Send; A `AReplyFromThePageReachesTheAgent` and the [mobile skill reply](../e2e/web/skills_test.go) |
| Answer a question | Full-width, scrollable answer view from either list; P `AQuestionIsAnsweredFromThePicker`, `TheInboxAnswersAQuestionInAShortPopup` | Agent terminal; A `AQuestionIsAnsweredFromTheLiveTerminal`. Text: A `TextAnswerStopsAtTheNextQuestion` checks that a shortcut does not confirm the next question |
| Answer an approval | Interactive answer; P `ABlockedAgentIsAnsweredFromThePicker` | Agent terminal; A `ABlockedAgentIsAnsweredFromTheLiveTerminal`. Text: A `APhoneOpensAnAgentFromTheInbox` checks draft retention and confirmed input. The browser keeps a stale answer for review instead of sending it as a message. Human-only; never automate a decision |
| Find the agent that needs attention | `I` → agent; capital `S` switches to its window; P `TheInboxListsWhatNeedsYouAndOpensIt` | Inbox → agent; A same test |
| Create from Inbox | `c` opens the picker’s create form, `Esc` returns; P `CreateFromInbox` | **+** opens New session, Cancel returns; A `CreateFromInbox` |
| Search Inbox agents | `/` → fuzzy query; P `TheInboxListsWhatNeedsYouAndOpensIt`, `TUIOpensTheRequestedViewWithoutCreatingASession` | Search agents; A `TheInboxListsWhatNeedsYouAndOpensIt` |
| Group Inbox agents by a facet | Inbox `b`; P `TheInboxRemembersCategoryGrouping` | Filter and group → Group by; A same test. Both keep attention first and remember their own choice |
| Filter and group by facets, label a session | `f`, `b`, `L`; P `ASessionIsLabelledAndFilteredToByItsLabel` | Filter and group, Session actions → New label; S `SessionsAreLabelledFilteredAndGrouped`. Both read `present/testdata/facets.json` |
| Return from Inbox to Sessions | Inbox `P`; P `TUIOpensTheRequestedViewWithoutCreatingASession`, `TheInboxListsWhatNeedsYouAndOpensIt` | Sessions navigation link; A `TheInboxListsWhatNeedsYouAndOpensIt` |
| Mark matching results seen or settled | Inbox `E` / `D`; P `InboxBulkMarksOnlyMatchingResults` | Inbox actions → Mark all seen / Settle all; A same test |
| Mark a reply seen | Inbox `e`; P `TheInboxListsWhatNeedsYouAndOpensIt` | Open the Inbox item, session or agent; A same test and `OpeningASessionAcknowledgesOnlyItsDisplayedResult` |
| Pin or unpin; pinned agents keep a section at the top | Inbox `p`; P `TheInboxListsWhatNeedsYouAndOpensIt` | Pin / Unpin; A `AnAgentIsPinnedSnoozedAndSettledFromThePage` |
| Snooze or bring back | Inbox `z`, `H` for hidden rows; P same Inbox test | Snooze / End snooze; A same mark test |
| Settle or reopen attention | Inbox `d`; P same Inbox test | Settle / Unsettle; A same mark test |
| See an automation's source and launch settings | Automations → Source and definition; P `TheAutomationsShowSourcesAndLaunchSettings` | Automations → Source and Definition; A same test, on phone and desktop |
| Leave Automations for Sessions or Inbox | `P` or `I`; P `TheAutomationsScreenManagesAutomations` | Sessions or Inbox link; A same test |
| Compare recent automation durations and outcomes by host | Grouped list and duration bars above either view; `t` for individual runs; P `TheAutomationsScreenManagesAutomations` | Grouped list and interactive duration bars above either view; Runs for individual runs; A same test |
| Inspect an automation definition | `a` → rule; P `TheAutomationsScreenManagesAutomations` | Automations → rule; A same test |
| Pause or resume an automation | Space; P same automation test | Pause / Resume; A same test |
| Run an automation now | `r`; P same automation test | Run now; A same test. Neither bypasses the owning daemon's admission checks |
| Inspect agent time and input/output totals for the same automation run | Scaled sparklines, ←/→; P `AutomationHistoryMeasuresAgentWork` | Paired charts, hover, tap or ←/→; A same test |
| Inspect run history | `t`; P same automation test | Runs; A same test |
| Remove an automation | `x`, confirm; P same automation test | Remove…, confirm; A same test |

## Deliberate differences

- **Work mark in rows:** the picker's REVIEW column marks a row whose checkout holds work no remote has. Browser rows keep the name's line clear and show the same facts in the open session's chip; **Only on this machine** lists those sessions in either client.
- **Restart a run:** `R` in the owning host's TUI ([restart E2E](../e2e/picker/restart_test.go)). No web RPC authority, button or indirect restart. Open the owning host's TUI to do it.
- **Quick-jump tags:** a terminal navigation aid, not shared metadata. The browser uses searchable session links; it does not assign tags. Modal key help, leaving a popup, folding panes of the interface and scrolling have client-native controls, not shared daemon actions.
- **Theme:** `ui_config.picker.theme` colors the TUI and its Markdown previews, not the pane's own terminal output or the browser. Both clients still offer the Terminal and Text views above.
- **Live terminal:** browser-only, on every linked host that streams its panes ([test](../e2e/web/create_test.go) `AnotherHostsPaneStreamsAndTakesKeysOnTheSamePage`). A person in a terminal switches to the session instead. A host that cannot stream shows a read-only screen.
- **Widgets and native plugins:** browser-only. [Session widgets](../e2e/web/extensions_test.go) queue a message when clicked. [Native plugins](../e2e/web/plugins_test.go) use the serving host's selection. [Independent installation](../e2e/web/unbundled_test.go) runs under `make test-web-plugins`.
- **Message queue:** the browser lists, edits and removes waiting messages above the message box (`WebQueuesWhatIsTypedAndWhatAWidgetSends`). The picker says that a reply was queued; `muxsy agent queue` and `muxsy agent unsend` list and remove from a terminal.
- **Files:** browser-only live worktree browsing, search and annotation
  ([Files tests](../e2e/web/files_test.go)). The picker does not render source.
- **Walkthroughs:** browser-only, for the same reason: Guide and Annotated diff draw an agent's notes over the diff ([walkthrough test](../e2e/web/walkthrough_test.go)). A person in a terminal can ask the agent for one.
- **Changes and annotations:** the browser renders diffs and submits its own annotations. Both clients offer Uncommitted, Published and Everything (`TestWebComparesPublishedAndLocalPRChanges`, `TestPickerComparesPublishedAndLocalPRChanges`). The terminal picker hands the selected comparison to a configured comparison-aware local viewer with capital `C`; it does not render diffs itself or share browser drafts. [Browser Changes tests](../e2e/web/changes_test.go) and [picker PTY tests](../e2e/picker/changes_test.go) exercise the two paths.
