import { act, fireEvent, render, screen } from "@testing-library/react";
import { expect, it } from "bun:test";
import type { ReactNode } from "react";
import { useAnnotationTools } from "../Annotations/annotationTools.ts";
import { AnnotationWorkspace } from "../Annotations/AnnotationWorkspace.tsx";
import { AnnotationDrafts } from "../Annotations/Drafts.tsx";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { agent } from "../../model/fixtures.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { MessageBox } from "./MessageBox.tsx";

function page(children: ReactNode) {
  return render(
    <DaemonContext value={new MockDaemon(0)}>
      <AnnotationDrafts>{children}</AnnotationDrafts>
    </DaemonContext>,
  );
}

it("offers the box, or why there is none", () => {
  const asks = agent("a1", { state: "awaiting_input" });
  const { rerender } = page(<MessageBox address="a1" agent={agent("a1")} />);

  const show = (box: ReactNode) =>
    rerender(
      <DaemonContext value={new MockDaemon(0)}>
        <AnnotationDrafts>{box}</AnnotationDrafts>
      </DaemonContext>,
    );

  expect(screen.getByRole("textbox", { name: /^Message/ })).toBeTruthy();

  show(<MessageBox address="a1" agent={asks} question={{ hash: "h" }} />);
  expect(screen.getByRole("textbox", { name: /^Answer/ })).toBeTruthy();

  // Away from its question, the box could only be answered blind.
  show(<MessageBox address="a1" agent={asks} />);
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(
    screen.getByRole("link", { name: "Answer agent" }).getAttribute("href"),
  ).toBe("#/inbox/a1");

  show(<MessageBox address="a1" agent={agent("a1", { state: "exited" })} />);
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(screen.getByText(/This agent exited/)).toBeTruthy();
});

function Annotate() {
  const tools = useAnnotationTools();

  return (
    <button
      type="button"
      onClick={() =>
        tools?.open({
          anchor: {
            kind: "text",
            reply: "r",
            start: 0,
            end: 3,
            excerpt: "yes",
            href: "#",
          },
        })
      }
    >
      Annotate
    </button>
  );
}

it("shows a draft's notes once, however many of its workspaces are open", () => {
  page(
    <AnnotationWorkspace address="a1" composer={null}>
      <AnnotationWorkspace address="a1" composer={<p>The box</p>}>
        <Annotate />
      </AnnotationWorkspace>
    </AnnotationWorkspace>,
  );

  expect(screen.getByText("The box")).toBeTruthy();

  act(() => screen.getByRole("button", { name: "Annotate" }).click());
  fireEvent.change(screen.getByRole("textbox", { name: "Annotation" }), {
    target: { value: "Why?" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Add annotation" }));

  expect(
    screen.getAllByRole("complementary", { name: "Draft annotations" }),
  ).toHaveLength(1);
});
