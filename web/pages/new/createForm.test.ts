import { Schema } from "effect";
import { describe, expect, it } from "bun:test";
import fixture from "../../../internal/ui/picker/core/testdata/createform.json";
import {
  emptyAnswers,
  effortsOf,
  fieldsOf,
  nameDefault,
  requestOf,
  reviewLabel,
  type CreateCall,
  type HostChoices,
} from "./createForm.ts";

const choices: HostChoices = {
  repos: [{ name: "muxsy", root: "/code/muxsy" }],
  agents: {
    default: "claude",
    installed: ["claude", "codex"],
    options: [{ kind: "claude", efforts: ["low", "high"], model: "sonnet" }],
  },
};

const sourceSchema = Schema.Struct({
  line: Schema.optional(Schema.String),
  review: Schema.optional(Schema.String),
});

// madeSchema reads what a call makes, in the fixture's terms.
const madeSchema = Schema.Struct({
  name: Schema.optional(Schema.String),
  dir: Schema.String,
  start: Schema.optional(
    Schema.Struct({
      new: Schema.optional(Schema.Struct({ line: Schema.String })),
      derive: Schema.optional(
        Schema.Struct({ line: Schema.String, source: sourceSchema }),
      ),
    }),
  ),
  source: Schema.optional(sourceSchema),
  prompt: Schema.optional(Schema.String),
  kind: Schema.optional(Schema.String),
  agent: Schema.optional(Schema.String),
  unique: Schema.optional(Schema.Boolean),
});

function madeBy(call: CreateCall) {
  const made = Schema.decodeUnknownSync(madeSchema)(call.params);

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
    const shared: HostChoices = {
      repos: fixture.repos,
      agents: { ...fixture.agents, options: [] },
    };

    const root = fixture.repos[0]?.root ?? "";
    expect(reviewLabel({ ...emptyAnswers("local"), repo: root }, shared)).toBe(
      "Merge request",
    );

    for (const sample of fixture.cases) {
      const startFrom = Schema.decodeUnknownSync(
        Schema.Literals(["default", "line", "review"]),
      )(sample.answers.startFrom ?? "default");

      const answers = {
        ...emptyAnswers("local"),
        ...sample.answers,
        startFrom,
        repo: sample.answers.repo ? root : "",
      };

      expect<readonly unknown[]>([
        sample.name,
        fieldsOf(answers, shared, []),
        nameDefault(answers, shared),
      ]).toEqual([sample.name, sample.fields, sample.default]);
      const request = requestOf(answers, shared);

      if ("needs" in sample) {
        expect<readonly unknown[]>([
          sample.name,
          "need" in request ? request.need : "a call",
        ]).toEqual([sample.name, sample.needs]);
        continue;
      }

      const want = { worktree: false, ...sample.request };
      expect<readonly unknown[]>([
        sample.name,
        "call" in request ? madeBy(request.call) : request,
      ]).toEqual([sample.name, want]);
    }
  });

  it("does not fall back to home or a different agent when a saved choice disappears", () => {
    const answers = {
      ...emptyAnswers("studio"),
      name: "work",
      prompt: "review",
    };

    expect(requestOf({ ...answers, repo: "/missing" }, choices)).toMatchObject({
      need: "repo",
    });
    expect(requestOf({ ...answers, agent: "missing" }, choices)).toMatchObject({
      need: "agent",
    });
  });

  it("takes a listed model's efforts over init.lua's, and none when neither says", () => {
    const answers = { ...emptyAnswers("local"), prompt: "go", model: "opus" };
    expect(
      effortsOf(answers, choices, [{ id: "opus", efforts: ["max"] }]),
    ).toEqual(["max"]);
    expect(effortsOf({ ...answers, agent: "codex" }, choices, [])).toEqual([]);
  });
});
