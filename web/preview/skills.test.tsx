import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { expect, it } from "bun:test";
import { PromptInput } from "../components/PromptInput/PromptInput.tsx";
import fixture from "../../internal/ui/picker/core/testdata/skills.json";
import {
  matchingSkills,
  type SkillTarget,
} from "../components/PromptInput/useSkills.ts";
import { DaemonContext } from "../hooks/useDaemon.ts";
import { MockDaemon } from "./MockDaemon.ts";

it.each(fixture.cases)(
  "ranks skills like the picker for '/$query'",
  ({ query, want }) => {
    const skills = fixture.names.map((name) => ({ name, insert: `/${name}` }));
    expect(matchingSkills(skills, query).map((skill) => skill.name)).toEqual(
      want,
    );
  },
);

function Draft({ target }: { target: SkillTarget }) {
  const [value, setValue] = useState("");

  return (
    <PromptInput id="draft" value={value} onChange={setValue} target={target} />
  );
}

it.each<{ target: SkillTarget; insert: string }>([
  {
    target: { kind: "claude", host: "local", dir: "~" },
    insert: "/review-tests",
  },
  { target: { agent: "search" }, insert: "$review-tests" },
  { target: { agent: "sync" }, insert: "/skill:review-tests" },
])(
  "filters slash suggestions and inserts $insert with Tab",
  async ({ target, insert }) => {
    render(
      <DaemonContext value={new MockDaemon(0)}>
        <Draft target={target} />
      </DaemonContext>,
    );
    const prompt = screen.getByRole("textbox");
    fireEvent.change(prompt, { target: { value: "repo/re" } });
    expect(screen.queryByRole("listbox")).toBeNull();

    fireEvent.change(prompt, { target: { value: "run /" } });
    await screen.findByRole("option", { name: "diagnosing-bugs" });
    fireEvent.change(prompt, { target: { value: "run /re" } });
    expect(
      screen
        .getAllByRole("option")
        .map((option) => option.getAttribute("aria-label")),
    ).toEqual(["review", "review-tests"]);

    fireEvent.keyDown(prompt, { key: "ArrowDown" });
    fireEvent.keyDown(prompt, { key: "Tab" });
    expect(prompt).toHaveProperty("value", `run ${insert} `);
    expect(screen.queryByRole("listbox")).toBeNull();
  },
);

it("keeps the touch gesture available to activate a skill", async () => {
  render(
    <DaemonContext value={new MockDaemon(0)}>
      <Draft target={{ kind: "claude", host: "local", dir: "~" }} />
    </DaemonContext>,
  );
  const prompt = screen.getByRole("textbox");
  fireEvent.change(prompt, { target: { value: "/TeSt" } });
  const option = await screen.findByRole("option", { name: "review-tests" });

  expect(fireEvent.pointerDown(option, { pointerType: "touch" })).toBe(true);
  expect(fireEvent.mouseDown(option)).toBe(false);
  fireEvent.click(option);
  expect(prompt).toHaveProperty("value", "/review-tests ");
  expect(document.activeElement).toBe(prompt);
  expect(screen.queryByRole("listbox")).toBeNull();
});
