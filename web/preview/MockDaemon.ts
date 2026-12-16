import { z } from "zod";
import { ErrorCode, Method, RpcError, type Agent } from "../api/contracts.ts";
import type { DaemonSnapshot } from "../api/daemonStore.ts";
import type { JsonValue } from "../api/rpc.ts";
import type { WebDaemon } from "../hooks/useDaemon.ts";
import { Attention } from "../model/lamp.ts";
import { AgentState, asking, qualified } from "../model/present.ts";
import { previewAutomations } from "./automations.ts";
import { previewChanges } from "./changes.ts";
import { longReply, previewList, previewScreen } from "./data.ts";

function markedStatus(agent: Agent, marks: NonNullable<Agent["attention"]>) {
  if (marks.snoozed_until && Date.parse(marks.snoozed_until) > Date.now()) {
    return Attention.snoozed;
  }
  if (asking(agent)) {
    return Attention.needsYou;
  }
  if (marks.returned_at <= (marks.settled_at ?? "")) {
    return Attention.settled;
  }
  if (agent.state === AgentState.working) {
    return Attention.working;
  }
  if (marks.returned_at > (marks.seen_at ?? "")) {
    return marks.reason === "failed" ? Attention.needsYou : Attention.unread;
  }
  return Attention.idle;
}

const addressParams = z.object({ agent: z.string() });
const automationParams = z.object({ automation: z.string() });
const agentKind = z.enum(["claude", "codex", "pi"]);
const skillTarget = z.union([addressParams, z.object({ kind: agentKind })]);
const skillPrefixes = { claude: "/", codex: "$", pi: "/skill:" };
const previewSkills = [
  { name: "code-simplification", description: "Simplify code without changing behavior" },
  { name: "diagnosing-bugs", description: "Reproduce a bug and test the fix" },
  { name: "doc-coauthoring", description: "Draft and refine documentation" },
  { name: "review", description: "Review the proposed changes" },
  { name: "review-tests", description: "Look for gaps in test coverage" },
];
const textParams = addressParams.extend({ text: z.string() });
const answerParams = textParams.extend({ screen_hash: z.string() });
const markParams = addressParams.extend({
  action: z.enum(["seen", "settle", "unsettle", "snooze", "unsnooze", "pin", "unpin"]),
  through: z.string().optional(),
  until: z.string().optional(),
});

export class MockDaemon implements WebDaemon {
  #state = { connection: { state: "live" }, list: previewList(), settings: {}, self: "Mock preview", automations: 0 } satisfies DaemonSnapshot;
  #listeners = new Set<() => void>();
  #automations = previewAutomations();
  #replies = new Map([["checkout", longReply], ["search", "The search layout is ready for review."], ["studio/docs", "I updated the onboarding guide and verified the links."]]);

  snapshot = (): DaemonSnapshot => this.#state;

  subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };

  async setSetting(key: string, value: string): Promise<void> {
    this.#state = { ...this.#state, settings: { ...this.#state.settings, [key]: value } };
    this.#notify();
  }

  async pairWith(): Promise<never> {
    throw new Error("The mock preview does not pair with a daemon.");
  }

  async ticket(): Promise<never> {
    throw new Error("The mock preview shows terminal snapshots only.");
  }

  async call<T extends z.ZodType>(method: string, params: JsonValue, schema: T): Promise<z.output<T>> {
    return schema.parse(this.#result(method, params));
  }

  #notify(): void {
    for (const listener of this.#listeners) {
      listener();
    }
  }

  #agent(address: string): Agent {
    const agent = this.#state.list.agents.find((entry) => qualified(entry.host, entry.id) === address);
    if (!agent) {
      throw new Error(`No preview agent named ${address}.`);
    }
    return agent;
  }

  #updateAgent(old: Agent, updated: Agent): void {
    const list = this.#state.list;
    this.#state = { ...this.#state, list: { ...list, agents: list.agents.map((entry) => entry === old ? updated : entry) } };
    this.#notify();
  }

  #result(method: string, params: JsonValue) {
    switch (method) {
      case Method.read: {
        const { agent } = addressParams.parse(params);
        const { state, since } = this.#agent(agent);
        return { agent, reply: this.#replies.get(agent), screen: previewScreen(state), screen_hash: since };
      }
      case Method.send: {
        const { agent, text } = textParams.parse(params);
        this.#receive(agent, text);
        return { id: "mock-message", agent, state: "submitted" };
      }
      case Method.input: {
        const { agent, text, screen_hash } = answerParams.parse(params);
        const current = this.#agent(agent);
        if (!asking(current)) {
          throw new RpcError(ErrorCode.notWaiting, "The preview agent is not waiting.");
        }
        if (screen_hash !== current.since) {
          throw new RpcError(ErrorCode.screenChanged, "The preview question changed.");
        }
        const updated = this.#receive(agent, text);
        return { agent, state: updated.state, screen: previewScreen(updated.state), screen_hash: updated.since, changed: true };
      }
      case Method.mark:
        return { agent: this.#mark(markParams.parse(params)) };
      case Method.preview:
        return { pane: "%shell", screen: "\x1b[36m$ tail -f server.log\x1b[0m\ninfo  Server listening on port 3000\ninfo  GET /health 200 4ms" };
      case Method.restore:
        throw new RpcError(ErrorCode.noSnapshot, "No saved layout in the mock preview.");
      case Method.changes: {
        const input = z.object({ comparison: z.string().optional(), handle: z.string().optional(), session: z.string(), contains: z.string().optional(), path: z.string().optional(), full_context: z.boolean().optional() }).parse(params);
        return previewChanges(input);
      }
      case Method.repos:
        return { repos: [{ name: "storefront", root: "/demo/storefront", default_line: "main" }] };
      case Method.kinds:
        return { default: "claude", installed: agentKind.options };
      case Method.models:
        return { models: [] };
      case Method.skills: {
        const target = skillTarget.parse(params);
        const kind = "agent" in target ? agentKind.parse(this.#agent(target.agent).kind) : target.kind;
        const prefix = skillPrefixes[kind];
        return {
          skills: previewSkills.map((skill) => ({ ...skill, insert: prefix + skill.name })),
          listed_at: new Date().toISOString(),
        };
      }
      case Method.automations:
        return {
          automations: this.#automations.map(({ runs, ...automation }) => ({ ...automation, last_run: runs.at(-1) })),
          warnings: [],
        };
      case Method.automationRuns: {
        const { automation } = automationParams.parse(params);
        const entry = this.#automations.find((candidate) => candidate.address === automation);
        if (!entry) {
          throw new Error(`No preview automation named ${automation}.`);
        }
        return { runs: entry.runs };
      }
      default:
        throw new Error(`${method} is not simulated in the mock preview.`);
    }
  }

  #receive(address: string, text: string): Agent {
    const agent = this.#agent(address);
    const now = new Date().toISOString();
    const quoted = text.split("\n").map((line) => `    ${line}`).join("\n");
    this.#replies.set(address, `**Mock reply**\n\nReceived:\n\n${quoted}`);
    const updated = {
      ...agent,
      state: AgentState.settled,
      outcome: "ok",
      since: now,
      attention: { status: Attention.unread, returned_at: now, pinned: agent.attention?.pinned },
    };
    this.#updateAgent(agent, updated);
    return updated;
  }

  #mark({ agent: address, action, through, until }: z.output<typeof markParams>): Agent {
    const agent = this.#agent(address);
    if (!agent.attention) {
      throw new Error("This preview agent has no Inbox marks.");
    }
    const attention = { ...agent.attention };
    switch (action) {
      case "seen": attention.seen_at = through; break;
      case "settle":
        if (through && through !== attention.returned_at) {
          throw new Error("The agent changed since it was shown.");
        }
        attention.settled_at = new Date().toISOString();
        attention.seen_at = attention.settled_at;
        break;
      case "unsettle": delete attention.settled_at; break;
      case "snooze": attention.snoozed_until = until; break;
      case "unsnooze": delete attention.snoozed_until; break;
      case "pin": attention.pinned = true; break;
      case "unpin": attention.pinned = false; break;
    }
    attention.status = markedStatus(agent, attention);
    const updated = { ...agent, attention };
    this.#updateAgent(agent, updated);
    return updated;
  }
}
