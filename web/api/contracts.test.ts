import { Result, Schema } from "effect";
import { describe, expect, it } from "bun:test";
import {
  madeSchema,
  sessionChangesSchema,
  sessionListSchema,
  terminalMessageSchema,
  uiSettingsSchema,
} from "./contracts.ts";
import { configuredPreferences, uiConfigSchema } from "../model/preferences.ts";

const validReview = {
  handle: "review",
  key: "checkout",
  comparison: "worktree",
  before: "tree",
  live: true,
};

const comparisons = [
  { ...validReview, after: "tree" },
  { ...validReview, comparison: "everything" },
  { ...validReview, comparison: "published", live: false },
  { ...validReview, comparison: "not-a-comparison" },
];

describe("Go wire defaults", () => {
  it.each([[null], [undefined], [[]]])(
    "normalizes an empty slice (%j) and encodes a canonical list",
    (empty) => {
      const decode = Schema.decodeUnknownSync(sessionListSchema);
      const list = decode({ all: empty, categories: empty, extra_field: true });

      expect(list).toEqual({
        all: [],
        agents: [],
        categories: [],
        facets: [],
        warnings: [],
        host_states: [],
      });
      expect(Schema.encodeSync(sessionListSchema)(list)).toEqual(list);
    },
  );

  it("only defaults absent or null settings; malformed values do not coerce", () => {
    const decode = Schema.decodeUnknownResult(uiSettingsSchema);

    expect(decode(null)).toEqual(Result.succeed({}));
    expect(decode(undefined)).toEqual(Result.succeed({}));
    expect(Result.isFailure(decode({ sort: 42 }))).toBe(true);
    expect(
      configuredPreferences(
        { sort: "branch", view: "terminal" },
        Schema.decodeUnknownSync(uiConfigSchema)({
          sort: "invalid",
          view: "text",
          category: 7,
          unused: "ignored",
        }),
      ),
    ).toEqual({ sort: "branch", view: "text" });
  });

  it("groups an inbox by category as the setting before inbox_group did, until it is chosen again", () => {
    const old = { inbox_group_by_category: "on" };

    expect(configuredPreferences(old, {}).inbox_group).toBe("category");
    expect(
      configuredPreferences({ ...old, inbox_group: "" }, {}).inbox_group,
    ).toBe("");
  });

  it("accepts either worktree representation and encodes the canonical session and path", () => {
    const decode = Schema.decodeUnknownSync(madeSchema);
    const fromId = decode({ id: "s1", worktree: "/tmp/w", warnings: null });

    expect(fromId).toEqual(
      decode({ session: "s1", worktree: { path: "/tmp/w" } }),
    );
    expect(fromId).toEqual({
      session: "s1",
      path: "/tmp/w",
      reused: undefined,
      warnings: [],
    });
    expect(Schema.encodeSync(madeSchema)(fromId)).toMatchObject({
      session: "s1",
      path: "/tmp/w",
      warnings: [],
    });
  });
});

describe("comparison identity", () => {
  it("accepts a live worktree without a pinned after-side", () => {
    const response = {
      review: validReview,
      root: "/tmp/review",
      files: null,
      unsearched: 0,
    };

    expect(
      Schema.decodeUnknownSync(sessionChangesSchema)(response),
    ).toMatchObject({ review: validReview, files: [] });
  });

  it.each(comparisons)(
    "rejects inconsistent wire identity $comparison $after",
    (review) => {
      const result = Schema.decodeUnknownResult(sessionChangesSchema)({
        review,
        root: "/tmp/review",
        files: [],
        unsearched: 0,
      });

      expect(Result.isFailure(result)).toBe(true);
    },
  );
});

it("decodes terminal notices without coercing dimensions or accepting arbitrary commands", () => {
  const decode = Schema.decodeUnknownResult(
    Schema.fromJsonString(terminalMessageSchema),
  );

  expect(decode('{"type":"size","cols":80,"rows":24}')).toEqual(
    Result.succeed({ type: "size", cols: 80, rows: 24 }),
  );
  expect(decode('{"type":"end"}')).toEqual(Result.succeed({ type: "end" }));
  expect(
    Result.isFailure(decode('{"type":"size","cols":"80","rows":24}')),
  ).toBe(true);
  expect(Result.isFailure(decode('{"type":"fit","cols":80,"rows":24}'))).toBe(
    true,
  );
  expect(Result.isFailure(decode('{"type"'))).toBe(true);
});
