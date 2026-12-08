# Anyone, agents included, may add any automation

Automations can be added at runtime through the API, CLI and MCP by people,
scripts and agents. That includes programs that run commands. Agents can
schedule their own follow-ups and checks, consistent with their having their
user's rights (ADR 0013).

The cost is accepted: an agent can leave behind code that runs later, outside
any turn you saw. These contain it:
- **A record of who added it.** The creator is recorded (an agent with its kind
  and session, or the pairing a forwarded add came through). Every change,
  `automation.add`, `remove`, `set` and `run`, is audited with the
  automation's name and what an add defined.
- **A loop guard.** A send carries the automation that caused it, and the turn
  it starts never triggers that automation again.
- **Caps.** 20 acting runs within an hour, or 3 failed runs in a row, pause
  an automation. Runs the policy skipped do not count toward the cap.
- **One prompt at a time.** An occurrence is skipped while the previous run is
  still going or its prompt is still queued.
- **Visible authorship.** An agent's automation prompts other agents in that
  agent's envelope, so the text never passes for the user's.

Rejected:
- Allowing only prompts at runtime.
- Letting only people add automations.
