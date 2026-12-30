import type { History, Turn } from "../api/contracts.ts";

const minute = 60_000;

const steps = [
  { tool: "read", text: "e2e/login_test.go" },
  { tool: "bash", text: "go test ./e2e -run Login -count=20" },
  { text: "It fails 3 times in 20, always after the redirect." },
  { tool: "edit", text: "e2e/login_test.go" },
  { tool: "bash", text: "go test ./e2e -run Login -count=50" },
];

/** A sample conversation that ends with reply, on two pages. */
export function previewHistory(
  agent: string,
  reply: string,
  working: boolean,
  before: string | undefined,
  now: number,
): History {
  const said = (
    id: number,
    prompt: string,
    answer: string,
    more: Partial<Turn> = {},
  ): Turn => ({
    id: `${agent}-${id}`,
    prompt,
    answer,
    outcome: "ok",
    began: new Date(now - (20 - id) * 10 * minute).toISOString(),
    ended: new Date(now - (20 - id) * 10 * minute + 4 * minute).toISOString(),
    ...more,
  });

  if (before) {
    return {
      agent,
      turns: Array.from({ length: 10 }, (_, index) =>
        said(
          index,
          `An older question, number ${index + 1}.`,
          "An older answer, with enough words to take a line or two of the conversation, so that scrolling up through several of these has somewhere to go.",
          { steps, step_count: 5 },
        ),
      ),
    };
  }

  return {
    agent,
    older: "first",
    turns: [
      said(
        16,
        "The login test fails now and then in CI. Find out why and fix it.",
        "The test raced the session cookie: it clicked **Account** before the redirect had set it.\n\n- It now waits for the cookie, not for a fixed time.\n- 50 runs in a row pass. It used to fail about 3 in 20.",
        { steps, step_count: 23 },
      ),
      said(17, "Is the same wait missing anywhere else?", "", {
        from: "a7",
        outcome: "aborted",
        steps: steps.slice(0, 2),
        step_count: 2,
      }),
      working
        ? said(18, "Then run the whole suite.", "", {
            running: true,
            outcome: undefined,
            began: new Date(now - 48_000).toISOString(),
            steps: [
              ...steps,
              ...steps,
              {
                tool: "bash",
                text: 'cd e2e && for run in 1 2 3; do\n  go test ./web -run "Login|Checkout|Retry" -count=20 -parallel 4 2>&1 | tee "/tmp/run-$run.log" | grep -E "^(ok|FAIL|---)" || true\ndone',
              },
            ],
            step_count: 11,
          })
        : said(18, "Then sum it up.", reply),
    ],
  };
}
