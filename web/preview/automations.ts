import {
  LOCAL_HOST,
  type Automation,
  type AutomationRun,
} from "../api/contracts.ts";

type PreviewAutomation = Omit<Automation, "last_run"> & {
  runs: AutomationRun[];
};

export function previewAutomations(now: number): PreviewAutomation[] {
  const at = (minutes: number) =>
    new Date(now + minutes * 60_000).toISOString();

  const policy = { host: LOCAL_HOST, missed: "skip", cap: 4, timeout: "2m" };

  return [
    {
      ...policy,
      address: "build-health",
      name: "build-health",
      source: "config",
      creator: { kind: "config" },
      schedule: { every: "30m", weekdays: [] },
      run: "function",
      next_due: at(18),
      runs: [
        ...[
          14, 26, 18, 0, 38, 21, 27, 19, 22, 33, 47, 24, 12, 0, 29, 36, 42, 18,
        ].map((seconds, index) => {
          const started = -42 - (18 - index) * 30;
          let outcome = "done";
          let reason;

          if (seconds === 0) {
            outcome = "skipped";
            reason = "Build already in progress";
          } else if (index === 4 || index === 10) {
            outcome = "failed";
            reason = "Build check failed";
          }

          return {
            id: `build-${index}`,
            trigger: "schedule",
            started: at(started),
            ended: at(started + seconds / 60),
            outcome,
            reason,
            calls: [],
          };
        }),
        {
          id: "health-1",
          trigger: "schedule",
          started: at(-42),
          ended: at(-41),
          outcome: "skipped",
          reason: "Build already in progress",
          calls: [],
        },
        {
          id: "health-2",
          trigger: "schedule",
          started: at(-12),
          ended: at(-11),
          outcome: "done",
          calls: [{ fn: "run_command", target: LOCAL_HOST, exit: 0 }],
        },
      ],
    },
    {
      ...policy,
      address: "weekly-project-upgrades",
      name: "weekly-project-upgrades",
      source: "config",
      creator: { kind: "config" },
      schedule: { daily: "14:00", weekdays: ["wed"] },
      run: "function",
      runs: [
        [32, 57, 12],
        [30, 54, 11],
        [34, 60, 12],
        [],
        [28, 49, 11],
        [26, 43, 9],
        [35],
        [],
        [22, 39, 8],
        [27, 50, 11],
        [20, 36, 8],
        [17, 32, 7],
      ].map(([minutes, input, output], index) => {
        const start = -(12 - index) * 7 * 24 * 60;
        const missing = index === 3 ? "failed" : "skipped";

        return {
          id: `upgrade-${index}`,
          trigger: "schedule",
          started: at(start),
          ended: at(start + 1.3 / 60),
          outcome: minutes ? "done" : missing,
          calls: [],
          agent_work: minutes
            ? {
                duration_ms: minutes * 60_000,
                tokens:
                  input && output
                    ? { input: input * 1000, output: output * 1000 }
                    : undefined,
              }
            : undefined,
        };
      }),
    },
    {
      ...policy,
      address: "release-notes",
      name: "release-notes",
      source: "runtime",
      creator: { kind: "person" },
      schedule: { daily: "09:00", weekdays: ["mon", "wed", "fri"] },
      prompt: "Draft release notes from the commits since the last tag.",
      target: { session: "Release verification", kind: "codex" },
      pause: "user",
      failures: 1,
      runs: [
        {
          id: "notes-1",
          trigger: "manual",
          started: at(-55),
          ended: at(-54),
          outcome: "failed",
          reason: "Release session not found",
          calls: [
            {
              fn: "send",
              target: "Release verification",
              error: "Session not found",
            },
          ],
        },
      ],
    },
    {
      ...policy,
      address: "studio/docs-review",
      host: "studio",
      name: "docs-review",
      source: "runtime",
      creator: {
        kind: "agent",
        agent: "docs",
        agent_kind: "claude",
        session: "Update onboarding guide",
      },
      event: {
        on: "agent.settled",
        session: "Update onboarding guide",
        outcome: "ok",
      },
      prompt: "Check the onboarding guide for broken links and stale commands.",
      target: { new: "docs-review", dir: "~/code/field-notes", kind: "claude" },
      runs: [
        {
          id: "docs-1",
          trigger: "event",
          started: at(-1),
          calls: [{ fn: "spawn", target: "docs-review" }],
        },
      ],
    },
    {
      ...policy,
      address: "sync-summary",
      name: "sync-summary",
      source: "runtime",
      creator: { kind: "person" },
      schedule: { every: "1h", weekdays: [] },
      next_due: at(48),
      prompt: "Summarize sync errors and flag anything that needs attention.",
      target: { session: "Background sync", kind: "pi" },
      runs: [],
    },
  ];
}
