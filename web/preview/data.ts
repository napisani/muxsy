import { Freshness, type SessionList } from "../api/contracts.ts";
import { agent, list, session } from "../model/fixtures.ts";
import { Attention } from "../model/lamp.ts";
import { AgentState } from "../model/present.ts";

export function previewList(now: number): SessionList {
  const scenarios = [
    {
      id: "checkout",
      name: "Checkout accessibility and keyboard navigation",
      branch: "checkout-a11y",
      kind: "claude",
      state: AgentState.awaitingInput,
      status: Attention.needsYou,
    },
    {
      id: "cache",
      name: "Cache migration",
      branch: "cache-migration",
      kind: "pi",
      state: AgentState.awaitingApproval,
      status: Attention.needsYou,
    },
    {
      id: "search",
      name: "Search results layout",
      branch: "search-layout",
      kind: "codex",
      state: AgentState.settled,
      status: Attention.unread,
    },
    {
      id: "sync",
      name: "Background sync",
      branch: "background-sync",
      kind: "pi",
      state: AgentState.working,
      status: Attention.working,
    },
    {
      id: "docs",
      name: "Update onboarding guide",
      branch: "onboarding",
      kind: "claude",
      state: AgentState.settled,
      status: Attention.idle,
      host: "studio",
    },
    {
      id: "release",
      name: "Release verification",
      branch: "release",
      kind: "codex",
      state: AgentState.settled,
      status: Attention.snoozed,
    },
  ];

  const scanned = new Date(now).toISOString();

  return list({
    categories: ["Work", "Personal"],
    host_states: [
      { name: "studio", freshness: Freshness.live, scanned_at: scanned },
      {
        name: "lab",
        freshness: Freshness.stale,
        scanned_at: scanned,
        error: "Host unreachable",
      },
    ],
    all: [
      ...scenarios.map(({ id, name, host, branch }, index) =>
        session(id, {
          name,
          host: host ?? "local",
          category: host ? "Personal" : "Work",
          last_attached: String(Math.floor(now / 1000) - index * 180),
          scanned_at: scanned,
          metadata: {
            project: host ? "field-notes" : "storefront",
            line: branch,
            review:
              index < 3
                ? {
                    id: String(142 - index),
                    label: `#${142 - index}`,
                    noun: "pull request",
                    state: "open",
                    title: "Retry a failed payment",
                    url: `https://forge.example/storefront/${142 - index}`,
                    checks: index === 0 ? "failing" : "passing",
                    failing: index === 0 ? ["unit", "e2e / checkout"] : [],
                    verdict: index === 0 ? "changes-requested" : "needed",
                    comments: index === 0 ? 2 : 0,
                    stack:
                      index === 0
                        ? {
                            position: 2,
                            total: 3,
                            root: "141",
                            below: {
                              label: "#141",
                              url: "https://forge.example/storefront/141",
                            },
                            above: {
                              label: "#143",
                              url: "https://forge.example/storefront/143",
                            },
                          }
                        : undefined,
                  }
                : undefined,
            work: {
              base: "main",
              uncommitted: index % 2 ? 0 : 3,
              ahead: index === 1 ? 0 : 2,
              behind: 14,
            },
          },
        }),
      ),
      session("shell", {
        name: "Logs and metrics",
        category: "Personal",
        scanned_at: scanned,
      }),
    ],
    agents: scenarios.map(({ id, host, kind, state, status }, index) => {
      const since = new Date(now - index * 180_000).toISOString();

      return agent(id, {
        host,
        kind,
        session: `$${id}`,
        ...(id === "sync"
          ? {
              model: "anthropic/claude-sonnet-4",
              effort: "high",
              selection_since: since,
              activity: {
                turn_started: since,
                last_tool: "Bash",
                tool_at: scanned,
                last_activity: scanned,
              },
              resources: {
                context: { at: since, used: 124_000, window: 200_000 },
                request: {
                  at: scanned,
                  duration_ms: 8_400,
                  usage: {
                    input: 12_482,
                    output: 1_204,
                    cache_read: 48_291,
                    cache_write: 0,
                  },
                },
              },
            }
          : undefined),
        state,
        since,
        outcome: state === AgentState.settled ? "ok" : undefined,
        attention: {
          status,
          returned_at: since,
          seen_at: status === Attention.idle ? since : undefined,
          snoozed_until:
            status === Attention.snoozed
              ? new Date(now + 3_600_000).toISOString()
              : undefined,
        },
      });
    }),
  });
}

const notes = [
  [
    "Navigation",
    "Focus returns to the selected row after closing detail, even when the list is long.",
  ],
  [
    "Output",
    "Long replies scroll independently from the header and the composer. The latest output stays visible until you scroll up.",
  ],
  [
    "Mobile layout",
    "The compose controls remain reachable at narrow widths. Check both a short landscape viewport and a tall portrait viewport.",
  ],
  [
    "Validation",
    "Tested keyboard navigation, deep links, and the empty state. Physical-device checks are still open.",
  ],
];

export const longReply = `## Checkout UI review\n\nI reviewed the checkout flow with keyboard and touch input. Here are the notes from each pass.\n\n${["First pass", "Follow-up", "Retest"].map((phase) => `### ${phase}\n\n${notes.map(([title, note]) => `- **${title}:** ${note}`).join("\n")}`).join("\n\n")}\n\nThe next step is to confirm how Back should work for a direct link.`;

export function previewScreen(state: string): string {
  const lines = Array.from(
    { length: 34 },
    (_, index) =>
      `  ${String(index + 1).padStart(2, "0")}  \x1b[32m✓\x1b[0m Checked checkout path ${index + 1}`,
  );

  return ["\x1b[36m$ npm test\x1b[0m", ...lines, "", screenTail(state)].join(
    "\n",
  );
}

function screenTail(state: string): string {
  switch (state) {
    case AgentState.awaitingInput:
      return "Should Back return to the Inbox when the agent was opened from a direct link?";
    case AgentState.awaitingApproval:
      return "Apply the cache migration to the sample database? (y/n)";
    case AgentState.working:
      return "Running the next batch…";
    default:
      return "All checks finished.";
  }
}
