# The daemon resolves host capabilities at startup

A shared `init.lua` may assign different capabilities on different machines.
The daemon supplies `muxsy_host` before evaluating the file, using the same
normalized name it uses for host routing. Lua chooses the requested policy.
The daemon resolves and installs that policy once at startup; clients and
repository recipes cannot turn on a capability the daemon disabled.

A reload can change definitions and other live settings without replacing a
running subsystem. Doctor reports the effective policy and whether it needs
a restart. This gives startup and shutdown one owner and avoids deciding
what an in-flight run means halfway through a reload.

Turning a capability off is not permission to delete its data. A host with
automations disabled has no runner. Re-enabling resumes at the next scheduled
occurrence instead of catching up. The daemon records the disabled period
apart from job data so ordinary downtime can still honor `missed`. Sends a
job queued before shutdown remain delivery records. Disabling restore
snapshots neither reads nor overwrites saved layouts.

Rejected:
- One configuration file per host, which duplicates shared policy.
- Live changes to subsystem availability, which would need to drain runs
  and reconcile open connections during ordinary config reload.
- Inferring off from an empty definitions table, which ignores runtime jobs.
