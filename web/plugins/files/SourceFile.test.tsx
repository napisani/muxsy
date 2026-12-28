import { fireEvent, render, within } from "@testing-library/react";
import { Effect, Schema } from "effect";
import { expect, it } from "bun:test";
import { Method } from "../../api/contracts.ts";
import {
  ToolsContext,
  type Editor,
} from "../../components/Annotations/annotationTools.ts";
import { DaemonContext, type WebDaemon } from "../../hooks/useDaemon.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { SourceFile } from "./SourceFile.tsx";

it("keeps the same path in two checkouts independently selectable and jumps only in the targeted reader", async () => {
  const daemon: WebDaemon = new MockDaemon(0);

  const request = Schema.decodeUnknownSync(
    Schema.Struct({ checkout: Schema.String, path: Schema.String }),
  );

  const calls: string[] = [];

  daemon.call = (method, params, schema) => {
    expect(method).toBe(Method.file);
    const { checkout, path } = request(params);
    calls.push(checkout + ":" + path);

    return Effect.succeed(
      Schema.decodeUnknownSync(schema)({
        text: checkout,
        fingerprint: checkout,
      }),
    );
  };

  const edits: Editor[] = [];
  const target = { session: "s1", pane: "%1" };

  const tools = {
    enabled: true,
    clearJump: () => {},
    open: (editor: Editor) => {
      edits.push(editor);
    },
  };

  const jump = {
    kind: "file" as const,
    href: "#/files",
    checkout: "two",
    path: "shared",
    fingerprint: "two",
    start: 1,
    end: 1,
    excerpt: "two",
  };

  const view = render(
    <DaemonContext value={daemon}>
      <ToolsContext value={tools}>
        {["one", "two"].map((checkout) => (
          <section key={checkout} aria-label={checkout}>
            <SourceFile
              path="shared"
              target={target}
              source={{ ...target, host: "local", checkout }}
              jump={checkout === "two" ? jump : undefined}
              line={checkout === "two" ? 1 : undefined}
              revision={0}
              positions={new Map()}
            />
          </section>
        ))}
      </ToolsContext>
    </DaemonContext>,
  );

  const first = within(view.getByRole("region", { name: "one" }));
  const second = within(view.getByRole("region", { name: "two" }));
  const one = await first.findByRole("button", { name: /Annotate .*line 1/ });
  const two = await second.findByRole("button", { name: /Annotate .*line 1/ });

  expect(document.activeElement).toBe(two);
  fireEvent.click(one);
  expect(edits.map(({ anchor }) => anchor)).toMatchObject([
    { checkout: "one", excerpt: "one" },
  ]);
  expect(calls.sort()).toEqual(["one:shared", "two:shared"]);
});
