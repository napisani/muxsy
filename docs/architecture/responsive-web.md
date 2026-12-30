# Responsive web guidelines

Use these guidelines when changing web layout, navigation, scrolling, or
terminal presentation. The Inbox is the first application of these rules;
[Web architecture](web.md) records how each page works today.

## Three layouts, one app

| Layout | List and detail | Design priority |
| --- | --- | --- |
| Phone (compact) | Show the list or full-screen detail, never both. One tap opens a row. | Give output the screen; keep Back and the active input reachable. |
| Tablet (medium) | Show both panes when they fit. Otherwise show one pane with a clear way back to the list. | Give the detail most of the room without squeezing either pane. |
| Desktop (expanded) | Keep the list beside the detail and mark the selection in the list. | Make scanning and switching fast without sacrificing the detail. |

Choose breakpoints from the space the content needs, not device names,
orientation, or user-agent strings. Check that the list can show meaningful
names and the detail can fit its output and composer before enabling a split.
A tablet in a narrow multitasking window can use the compact layout. Touch,
mouse, and keyboard support are independent of layout width.

## Where the code belongs

- **Pages own the workflow.** Keep the row, controls, and detail in the
  feature's directory. Share a component or hook when a second page needs the
  same behavior. Organize by feature, not by `mobile/`, `tablet/`, and
  `desktop/` copies of the app.
- **Layout owns pane placement.** Use viewport media queries for app chrome
  and pane geometry. Use container queries for controls that respond to the
  space in their pane. Use React to vary navigation or interaction only when
  CSS cannot express it. Keep any JavaScript breakpoint in sync with CSS and
  test both sides of the threshold.
- **Keep dropdowns with their controls.** Use native selects. Browser support
  for `base-select` puts options beside the field; other browsers keep their
  platform picker. For action menus, use `popoverTarget` and an auto popover.
  The shared styles anchor it to its opener, not to the viewport edge.
- **The URL owns selection.** The same detail link works at every width. A
  resize adds no history entry and does not change the selected agent. Use a
  real detail destination for compact navigation, not a dialog over the list.
  Provide an in-app Back to Inbox control that also works from a direct link.
- **One active detail.** Keep the detail subtree stable on resize. Key it by
  the selected agent, not by viewport; keep one composer and one live terminal
  for that agent. Resize the existing terminal to its allocated space rather
  than mounting another terminal. Preserve the draft and scrollback when the
  window resizes or rotates.
- **Give each pane a scroll owner.** The list, markdown output, terminal,
  and diff scroll independently. Do not add a scrolling document or a
  second wrapper that scrolls the same content. On return from compact
  detail, restore the list's position and focus the row that opened it, or a
  visible fallback if the row is gone. Move focus into compact detail when opening it; in a split, let
  keyboard focus stay in the list when selecting a row.

## Inbox behavior

- **Text is the default.** Keep each session's Inbox mode separate from
  Sessions. Put the Text and Terminal toggle before the other views' tabs. It is no
  tab: on a desktop screen the chat shows beside them. In Text,
  show the selected agent's last reply; keep questions and the answer
  workflow available for waiting agents.
- **The row opens the detail.** One tap opens the agent directly and hides
  the list on compact screens. Put the marks in the Session actions menu, in the header and on the row. Below
  48rem keep 44px targets. At tablet and desktop widths use 28px actions,
  32px fields, list rows starting at 28px and 26px file rows. Pointer type determines
  touch interactions, not the density of the layout.
- **Output takes the available space.** In Text, put the input and compact
  Send or Answer button side by side in a bottom row outside the output
  scroller. In Terminal, show the terminal without the text or composer.
  Keep the modes mutually exclusive in every agent panel, including Sessions.
  Account for safe areas and check that the software keyboard does not obscure input,
  focused controls, or the last readable lines.
- **Open at the bottom.** Follow new text or terminal output while the reader
  is at the bottom. Scrolling up pauses following; show a small **Jump to
  latest** action only while away from the bottom. It returns to the bottom
  and resumes following. Don't use a permanent word-count/Start/End toolbar.

## Verification

Extend the existing [Playwright suite](testing.md#one-driver-per-surface)
when changing responsive behavior. Cover a 320px phone, both sides of each
layout threshold, and an expanded desktop. Include a short landscape window
and a narrow detail pane inside a wide window when changing panel controls.

- Exercise touch and keyboard navigation: open a row, open a direct link,
  use Back and Forward, and verify selection, list scroll, and focus return.
- Resize the same page with an unsent draft, and separately with a live
  terminal. Verify that the route does not change, the draft survives, and
  the terminal keeps its stream and remains usable.
- Use long output to check initial bottom position, paused following, and
  Jump to latest. Verify marks, input, Send/Answer, and terminal controls
  remain reachable without page-wide horizontal scrolling.
- Check software keyboards, rotation, and safe areas on real mobile browsers
  before calling a keyboard-sensitive change done. Viewport emulation alone
  doesn't verify those behaviors.

## References

- [React: Preserving and resetting state](https://react.dev/learn/preserving-and-resetting-state)
- [MDN: CSS container queries](https://developer.mozilla.org/en-US/docs/Web/CSS/Guides/Containment/Container_queries)
- [Material: Adaptive list–detail layouts](https://developer.android.com/develop/adaptive-apps/guides/canonical-layouts)
- [WCAG 2.2: Reflow, focus, and target size](https://www.w3.org/TR/WCAG22/)
- [Playwright: Emulation](https://playwright.dev/docs/emulation)
