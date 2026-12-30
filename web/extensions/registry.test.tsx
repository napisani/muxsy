import { AnnotationWorkspace } from "../components/Annotations/AnnotationWorkspace.tsx";
import { AnnotationDrafts } from "../components/Annotations/Drafts.tsx";
import { useAnnotationTools } from "../components/Annotations/annotationTools.ts";
import { DaemonContext } from "../hooks/useDaemon.ts";
import { MockDaemon } from "../preview/MockDaemon.ts";
import { previewFiles } from "../preview/changes.ts";
import { routeOf } from "../app/route-fragment.ts";
import { describeFile } from "../model/source/changeModel.ts";
import review from "../examples/review-tools/index.ts";
import changesPlugin from "../plugins/changes/index.ts";
import filesPlugin from "../plugins/files/index.ts";
import { fireEvent, render } from "@testing-library/react";
import { Suspense, useEffect } from "react";
import { expect, it, vi } from "bun:test";
import { session } from "../model/fixtures.ts";
import { Passage } from "../components/Passage/Passage.tsx";
import { SourceLinks } from "../components/SourceLinks.tsx";
import { isPlugin } from "./loader.ts";
import { RegistryContext, collect } from "./registry.ts";
import { ViewMount, SelectionActions, PartMount } from "./Mount.tsx";
import type { Plugin, ViewProps } from "./contracts.ts";

const files: Plugin = {
  id: "muxsy.files",
  sdk: 1,
  view: { title: "Files", render: () => <p>Default files</p> },
};

const props: ViewProps = {
  target: { session: "s-test", pane: "%test", comparison: "worktree" },
  session: session("test"),
  back: "#/sessions",
  route: {},
  wide: false,
};

function mount(plugins: Plugin[]) {
  const result = collect(plugins);

  if (!result.ok) {
    throw new Error(result.problem);
  }

  return (
    <RegistryContext value={result.registry}>
      <SourceLinks source={props.target} />
      <ViewMount id="muxsy.files" model={props} />
    </RegistryContext>
  );
}

it("offers only installed views and disposes a replacement without losing the original", () => {
  const dispose = vi.fn();

  const replacement: Plugin = {
    id: "example.wrap",
    sdk: 1,
    replaceView: {
      id: files.id,
      render: function Wrapped({ Original, ...model }) {
        useEffect(
          () => () => {
            dispose();
          },
          [],
        );

        return (
          <section>
            Wrapped <Original {...model} />
          </section>
        );
      },
    },
  };

  const view = render(mount([replacement, files]));
  expect(view.getByText("Wrapped")).toBeTruthy();
  expect(view.getByText("Default files")).toBeTruthy();
  expect(view.queryByRole("link", { name: "Changes" })).toBeNull();
  view.rerender(mount([files]));
  expect(dispose).toHaveBeenCalledOnce();
  expect(view.getByText("Default files")).toBeTruthy();
  view.rerender(mount([]));
  expect(view.queryByText("Default files")).toBeNull();
  expect(view.getByRole("link", { name: "Back" }).getAttribute("href")).toBe(
    "#/sessions",
  );
});

it("refuses incompatible, duplicate and ambiguous registrations before publishing", () => {
  const wrap: Plugin = {
    id: "example.wrap",
    sdk: 1,
    replaceView: { id: files.id, render: () => null },
  };

  expect(collect([files, files]).ok).toBe(false);
  expect(isPlugin({ ...files, sdk: 2 })).toBe(false);
  expect(isPlugin(files)).toBe(true);
  expect(collect([files, wrap, { ...wrap, id: "example.again" }]).ok).toBe(
    false,
  );
});

it("falls back from a broken replacement and isolates failed selection actions", () => {
  const broken = () => {
    throw new Error("broken");
  };

  const addNote = vi.fn();

  const selection = {
    kind: "file" as const,
    path: "a",
    checkout: "one",
    fingerprint: "f",
    start: 1,
    end: 1,
    excerpt: "note",
    href: "#/files",
  };

  const plugin: Plugin = {
    id: "example.broken",
    sdk: 1,
    replaceView: { id: files.id, render: broken },
    selection: broken,
  };

  const good: Plugin = {
    id: "example.good",
    sdk: 1,
    selection: ({ addNote }) => (
      <button onClick={() => addNote("check")}>Check</button>
    ),
  };

  const result = collect([files, plugin, good]);

  if (!result.ok) {
    throw new Error(result.problem);
  }

  const view = render(
    <RegistryContext value={result.registry}>
      <ViewMount id={files.id} model={props} />
      <SelectionActions selection={selection} addNote={addNote} />
    </RegistryContext>,
    { onCaughtError: () => {} },
  );

  expect(view.getByText("Default files")).toBeTruthy();
  fireEvent.click(view.getByText("Check"));
  expect(addNote).toHaveBeenCalledWith("check");
  view.rerender(
    mount([
      files,
      {
        ...plugin,
        replaceView: { id: files.id, render: () => <p>Repaired</p> },
      },
    ]),
  );
  expect(view.getByText("Repaired")).toBeTruthy();
});

it("runs the external consumer with the real tree, selection and two embedded readers", async () => {
  const result = collect([review, changesPlugin, filesPlugin]);

  if (!result.ok) {
    throw new Error(result.problem);
  }

  const addNote = vi.fn();
  const onPick = vi.fn();

  const file = describeFile({
    path: "a.ts",
    status: "modified",
    patch: "@@ -1 +1 @@\n-old\n+new\n",
  });

  const selection = {
    kind: "file" as const,
    path: "a.ts",
    checkout: "one",
    fingerprint: "f",
    start: 1,
    end: 1,
    excerpt: "note",
    href: "#/files",
  };

  const daemon = new MockDaemon(0);

  const view = render(
    <DaemonContext value={daemon}>
      <RegistryContext value={result.registry}>
        <SourceLinks source={{ ...props.target, comparison: "published" }} />
        <SelectionActions selection={selection} addNote={addNote} />
        <Suspense fallback="Loading">
          <PartMount
            name="muxsy.changes/tree"
            model={{
              files: [file],
              flat: false,
              onPick,
              notes: new Map(),
              viewed: new Map(),
            }}
          />
          <ViewMount id={review.id} model={props} />
        </Suspense>
      </RegistryContext>
    </DaemonContext>,
  );

  const href = view
    .getByRole("link", { name: "Compare files" })
    .getAttribute("href");

  expect(routeOf(href ?? "")).toMatchObject({
    view: "extension",
    extension: review.id,
    comparison: "published",
    selected: props.target.session,
    pane: props.target.pane,
  });
  fireEvent.click(view.getByRole("button", { name: "Ask for tests" }));
  expect(addNote).toHaveBeenCalledWith("What tests cover a.ts?");
  fireEvent.click(await view.findByRole("button", { name: "a.ts" }));
  expect(onPick).toHaveBeenCalledWith("a.ts");
  fireEvent.click(view.getByRole("button", { name: "Show original tree" }));
  expect(
    await view.findByRole("button", { name: /a.ts.*modified/i }),
  ).toBeTruthy();
  expect(
    await view.findAllByRole("region", { name: "File contents" }),
  ).toHaveLength(2);
  expect(view.getAllByRole("heading").map((node) => node.textContent)).toEqual(
    expect.arrayContaining([...previewFiles.keys()].slice(0, 2)),
  );
});

it("keeps unsaved annotation text when an action suggests a note", () => {
  function Annotate() {
    const tools = useAnnotationTools();

    const anchor = {
      kind: "file" as const,
      path: "a.ts",
      checkout: "one",
      fingerprint: "f",
      start: 1,
      end: 1,
      excerpt: "note",
      href: "#/files",
    };

    return (
      <button
        type="button"
        onClick={() => tools?.open({ anchor, body: "My note" })}
      >
        Select
      </button>
    );
  }

  const result = collect([review]);

  if (!result.ok) {
    throw new Error(result.problem);
  }

  const view = render(
    <DaemonContext value={new MockDaemon(0)}>
      <RegistryContext value={result.registry}>
        <AnnotationDrafts>
          <AnnotationWorkspace address="agent" composer={null}>
            <Annotate />
          </AnnotationWorkspace>
        </AnnotationDrafts>
      </RegistryContext>
    </DaemonContext>,
  );

  fireEvent.click(view.getByText("Select"));
  fireEvent.click(view.getByText("Ask for tests"));
  expect(view.getByRole("textbox", { name: "Annotation" })).toHaveProperty(
    "value",
    "My note\nWhat tests cover a.ts?",
  );
});

it("lets one plugin draw a fenced language and falls back when it throws", () => {
  const chart: Plugin = {
    id: "acme.charts",
    sdk: 1,
    fences: { chart: ({ code }) => <figure>{`drawn ${code}`}</figure> },
    commands: [
      { id: "acme.charts.redraw", title: "Redraw", run: () => undefined },
    ],
  };

  const broken: Plugin = {
    id: "acme.broken",
    sdk: 1,
    fences: {
      plan: () => {
        throw new Error("no plan");
      },
    },
  };

  const answer =
    "Here:\n\n```chart\na,1\n```\n\n```plan\nfirst\n```\n\n```go\nx := 1\n```";

  const registration = collect([chart, broken]);

  if (!registration.ok) {
    throw new Error(registration.problem);
  }

  const quiet = vi.spyOn(console, "error").mockImplementation(() => undefined);

  const view = render(
    <RegistryContext value={registration.registry}>
      <Passage id="t1" text={answer} />
    </RegistryContext>,
  );

  quiet.mockRestore();
  expect(view.getByText("drawn a,1").tagName).toBe("FIGURE");
  expect(view.getByText("first").closest("pre")).not.toBeNull();
  expect(view.getByText("x := 1").closest("pre")).not.toBeNull();

  expect(
    collect([chart, { ...chart, id: "acme.other", commands: [] }]),
  ).toEqual({ ok: false, problem: "Two plugins draw chart code blocks." });

  expect(
    collect([
      {
        ...chart,
        commands: [{ id: "other.redraw", title: "x", run: () => undefined }],
      },
    ]).ok,
  ).toBe(false);
});
