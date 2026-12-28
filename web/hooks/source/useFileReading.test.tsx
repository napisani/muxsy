import { act, renderHook, waitFor } from "@testing-library/react";
import { Effect, Schema } from "effect";
import { expect, it } from "bun:test";
import { Method, RpcError, type ChangedFile } from "../../api/contracts.ts";
import type { JsonValue } from "../../api/rpc.ts";
import { DaemonContext, type WebDaemon } from "../../hooks/useDaemon.ts";
import { session } from "../../model/fixtures.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { describeFile } from "../../model/source/changeModel.ts";
import { useFileReading } from "./useFileReading.ts";

const index = "index ffffffffff..aaaaaaaaaa 100644\n";

const changed = {
  path: "new.ts",
  previous_path: "old.ts",
  status: "modified" as const,
};

const excerpt: ChangedFile = {
  ...changed,
  patch: `${index}@@ -2 +2 @@\n-const value = 'old';\n+const value = 'new';\n`,
};

const whole: ChangedFile = {
  ...changed,
  patch: `${index}@@ -1,3 +1,3 @@\n // beginning\n-const value = 'old';\n+const value = 'new';\n // end\n`,
};

const review = {
  handle: "h1",
  key: "k1",
  comparison: "worktree",
  before: "abc",
  live: true,
};

type Answer = (params: {
  full_context?: boolean;
}) => Effect.Effect<JsonValue, RpcError>;

const asked = Schema.decodeUnknownSync(
  Schema.Struct({ full_context: Schema.optional(Schema.Boolean) }),
);

// read renders one file's reading against a daemon whose changes answer is answer.
function read(file: ChangedFile & { deferred?: boolean }, answer: Answer) {
  const daemon: WebDaemon = new MockDaemon(0);

  daemon.call = (method, params, schema) =>
    method === Method.changes
      ? answer(asked(params)).pipe(
          Effect.flatMap((json) => Schema.decodeUnknownEffect(schema)(json)),
          Effect.mapError((error) =>
            error instanceof RpcError
              ? error
              : new RpcError({ code: -1, message: String(error) }),
          ),
        )
      : Effect.die(`unexpected ${method}`);

  return renderHook(
    () =>
      useFileReading({
        session: session("web"),
        pane: "%1",
        handle: "h1",
        file: describeFile(file),
        checkout: { root: "/repo", reviewKey: "k1" },
        visible: true,
      }),
    {
      wrapper: ({ children }) => (
        <DaemonContext value={daemon}>{children}</DaemonContext>
      ),
    },
  );
}

const changes = (files: ChangedFile[], more: Record<string, JsonValue> = {}) =>
  Effect.succeed({ review, root: "/repo", files, unsearched: 0, ...more });

it("shows a deferred file once its diff arrives", async () => {
  const view = read({ ...changed, patch: "", deferred: true }, () =>
    changes([excerpt]),
  );

  expect(view.result.current.status).toBe("Loading this file’s diff…");
  await waitFor(() => expect(view.result.current.status).toBeUndefined());
  expect(view.result.current.canonical.hunks).toHaveLength(1);
  expect(view.result.current.complete).toBe(false);
});

it("shows the whole file only when it is the comparison's file", async () => {
  const same = read(excerpt, ({ full_context }) =>
    changes(full_context ? [whole] : [excerpt], {
      full_context: Boolean(full_context),
    }),
  );

  expect(same.result.current.complete).toBe(false);
  act(() => same.result.current.expand());
  expect(same.result.current.loading).toBe(true);
  await waitFor(() => expect(same.result.current.complete).toBe(true));
  expect(same.result.current.shown.hunks[0]?.lines).toHaveLength(4);
  expect(same.result.current.problem).toBeUndefined();

  const moved = read(excerpt, () =>
    changes(
      [{ ...whole, patch: whole.patch.replace("aaaaaaaaaa", "bbbbbbbbbb") }],
      { full_context: true },
    ),
  );

  act(() => moved.result.current.expand());
  await waitFor(() =>
    expect(moved.result.current.problem).toBe(
      "The file no longer matches this comparison. Refresh before opening more context.",
    ),
  );
  expect(moved.result.current.complete).toBe(false);
  expect(moved.result.current.shown).toBe(moved.result.current.canonical);
});

it("ignores a whole file read from another checkout, and says why a read failed", async () => {
  const elsewhere = read(excerpt, () =>
    changes([whole], { full_context: true, root: "/other" }),
  );

  act(() => elsewhere.result.current.expand());
  await waitFor(() =>
    expect(elsewhere.result.current.problem).toMatch(/no longer matches/),
  );
  expect(elsewhere.result.current.complete).toBe(false);

  const failing = read(excerpt, () =>
    Effect.fail(new RpcError({ code: 1002, message: "the session is gone" })),
  );

  act(() => failing.result.current.expand());
  await waitFor(() =>
    expect(failing.result.current.problem).toBe("the session is gone"),
  );
  expect(failing.result.current.loading).toBe(false);
});

it("rejects a deferred diff from a different open comparison", async () => {
  const view = read({ ...changed, patch: "", deferred: true }, () =>
    changes([excerpt], { review: { ...review, handle: "other" } }),
  );

  await waitFor(() =>
    expect(view.result.current.status).toContain("comparison changed"),
  );
  expect(view.result.current.canonical.deferred).toBe(true);
});
