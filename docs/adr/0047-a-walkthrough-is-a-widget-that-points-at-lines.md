# A walkthrough is a widget that points at lines

An agent's walkthrough of its changes is the data of an ordinary Session widget,
opened with `widget_open`. Two bundled web plugins, Guide and Annotated diff, look
for widgets whose data is a walkthrough. The daemon, its API and the MCP tools
know nothing of walkthroughs: only the plugins read the format, and **Ask for
walkthrough** sends it to the agent. An agent needs nothing but the muxsy binary.

A note names its first line and quotes the lines it is about. The views read the
code live from the same comparison as Changes, so it stays selectable,
annotatable and current. The page looks for each quote in the diff. After an edit
a note follows its lines to the one place they moved to, or says that they are not
in the diff. A walkthrough the page cannot decode is shown with what is wrong.

The cost is that a mistake shows when a person opens the page, not when the agent
publishes, and that quotes count toward the 32 KiB of a widget's data.

Rejected:
- A daemon method, command and MCP tool that check a walkthrough before it is
  published. They would put one plugin's format in the core and in every agent's
  tool list. If bad notes prove common, a way for any plugin to check a widget's
  data would serve them all.
- A publishing script: it needs a JavaScript runtime beside muxsy.
