# Plugins get the page's own access

The plugin SDK exports the page's daemon connection, live state, wire
contracts and unsent messages, not one function per feature. The original
design kept these back. But a native plugin is already trusted code with
the page's authority ([ADR 0040](0040-web-plugin-trust.md)), so holding them
back protected nothing. It meant that a plugin needing one more read had to
change and rebuild muxsy, which defeats plugins that publish on save.

The daemon still decides what a paired browser may do, and refuses the rest.
A plugin can now send a message or change a Session without the person
pressing Send. Reviewing plugin source is the control, as it is for anything
else a plugin does.

Plugins therefore depend on muxsy's wire contracts. A protocol change can
break one, and typechecking plugins against the SDK is how to find out. New
places in the page to put things still need a change to muxsy.
