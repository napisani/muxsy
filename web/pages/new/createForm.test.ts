import { describe, expect, it } from "vitest";
import fixture from "../../../internal/ui/picker/core/testdata/createform.json";
import { z } from "zod";
import { emptyAnswers, effortsOf, fieldsOf, nameDefault, requestOf, type CreateCall, type HostChoices } from "./createForm.ts";

const choices: HostChoices = {
  repos: [{ name: "muxsy", root: "/code/muxsy" }],
  agents: { default: "claude", installed: ["claude", "codex"], options: [{ kind: "claude", efforts: ["low", "high"], model: "sonnet" }] },
};

const sourceSchema = z.object({ branch: z.string().optional(), pull_request: z.string().optional() });

// madeSchema reads what a call makes, in the fixture's terms.
const madeSchema = z.object({
  name: z.string().optional(),
  dir: z.string(),
  start: z.object({
    new: z.object({ line: z.string() }).optional(),
    derive: z.object({ line: z.string(), source: sourceSchema }).optional(),
  }).optional(),
  source: sourceSchema.optional(),
  prompt: z.string().optional(),
  kind: z.string().optional(),
  agent: z.string().optional(),
  unique: z.boolean().optional(),
});

function madeBy(call: CreateCall) {
  const made = madeSchema.parse(call.params);
  if (made.start) {
    expect(made.name).toBeUndefined();
  }
  return {
    name: made.start?.derive?.line ?? made.start?.new?.line ?? made.name,
    source: made.start?.derive?.source ?? made.source,
    dir: made.dir,
    worktree: made.start !== undefined,
    prompt: made.prompt,
    kind: made.kind ?? made.agent,
    unique: made.unique,
  };
}

describe("the create form", () => {
  it("shows the fields, names and sessions the picker's form does, from the fixture the Go test reads", () => {
    const shared: HostChoices = { repos: fixture.repos, agents: { ...fixture.agents, options: [] } };
    const root = fixture.repos[0]?.root ?? "";
    for (const sample of fixture.cases) {
      const startFrom = z.enum(["default", "branch", "pull_request"]).default("default").parse(sample.answers.startFrom);
      const answers = { ...emptyAnswers("local"), ...sample.answers, startFrom, repo: sample.answers.repo ? root : "" };
      expect([sample.name, fieldsOf(answers, shared, []), nameDefault(answers, shared)]).toEqual([sample.name, sample.fields, sample.default]);
      const request = requestOf(answers, shared);
      if ("needs" in sample) {
        expect([sample.name, "need" in request ? request.need : "a call"]).toEqual([sample.name, sample.needs]);
        continue;
      }
      const want = { worktree: false, ...sample.request };
      expect([sample.name, "call" in request ? madeBy(request.call) : request]).toEqual([sample.name, want]);
    }
  });

  it("takes a listed model's efforts over init.lua's, and none when neither says", () => {
    const answers = { ...emptyAnswers("local"), prompt: "go", model: "opus" };
    expect(effortsOf(answers, choices, [{ id: "opus", efforts: ["max"] }])).toEqual(["max"]);
    expect(effortsOf({ ...answers, agent: "codex" }, choices, [])).toEqual([]);
  });
});
