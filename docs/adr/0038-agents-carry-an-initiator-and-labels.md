# Agents carry an initiator and labels, which their children inherit

An orchestrator needs to find the agents it started, and a person needs to
see why an agent exists. Each agent records its initiator: a person, the
agent identity that started it, an automation, or a peer host. The daemon
finds the initiator as it finds a call's sender, from the calling process,
never from what the call says. Agents also carry key=value labels, set when
they are spawned or forked.

A child takes its initiator's labels, and its own win on the same key. One
label, such as `job=explore-7`, then reaches every agent of a job however
deep the spawning goes, and a selector matches them without walking a tree
across hosts. The calling host adds the labels before it forwards a call,
since the host that starts the agent cannot read another host's agents.

The identity keeps the initiator and labels of the run that first reported
its conversation, so a resumed run has them too. Labels are not edited after
an agent starts.

Rejected:
- A group record that agents join: it adds states, an owning host and five
  methods for what labels and a selector do.
- Selecting descendants by walking initiator links: a recursive walk on every
  call, across hosts.
- Naming the initiator by its run: the link would break on every resume.
