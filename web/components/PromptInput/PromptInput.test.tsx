import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "bun:test";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { PluginReporter } from "../../extensions/loader.ts";
import { collect, RegistryContext } from "../../extensions/registry.ts";
import { PromptInput } from "./PromptInput.tsx";

function Box({ value }: { value: string }) {
  return (
    <DaemonContext value={new MockDaemon(0)}>
      <label htmlFor="box">Message</label>
      <PromptInput id="box" value={value} onChange={() => {}} />
    </DaemonContext>
  );
}

it("sends on Enter, but never on the Enter that confirms composed text", () => {
  const send = vi.fn((event: { preventDefault: () => void }) =>
    event.preventDefault(),
  );

  render(
    <form onSubmit={send}>
      <Box value="日本" />
    </form>,
  );
  const box = screen.getByRole("textbox", { name: "Message" });

  fireEvent.keyDown(box, { key: "Enter", isComposing: true });
  // Safari reports this one after the composition has ended.
  fireEvent.keyDown(box, { key: "Enter", keyCode: 229 });
  fireEvent.keyDown(box, { key: "Enter", shiftKey: true });
  expect(send).not.toHaveBeenCalled();
  fireEvent.keyDown(box, { key: "Enter", keyCode: 13 });
  expect(send).toHaveBeenCalledOnce();
});

it("isolates a failing completion provider without reporting draft text", () => {
  const report = vi.fn();
  const change = vi.fn();

  const registration = collect([
    {
      id: "example.broken",
      sdk: 1,
      complete: ({ query }) => {
        throw new Error(query);
      },
    },
    {
      id: "example.reference",
      sdk: 1,
      complete: () => [{ name: "West", insert: "west" }],
    },
  ]);

  if (!registration.ok) {
    throw new Error(registration.problem);
  }

  render(
    <DaemonContext value={new MockDaemon(0)}>
      <RegistryContext value={registration.registry}>
        <PluginReporter value={report}>
          <PromptInput
            id="draft"
            target={{ agent: "a1" }}
            value="See @private"
            onChange={change}
          />
        </PluginReporter>
      </RegistryContext>
    </DaemonContext>,
  );
  const box = screen.getByRole("textbox");
  fireEvent.focus(box);
  expect(screen.getByRole("option", { name: "West" })).toBeTruthy();
  expect(report).toHaveBeenCalledWith(
    "example.broken",
    "Completion provider threw or returned invalid references.",
  );
  fireEvent.keyDown(box, { key: "Tab" });
  expect(change).toHaveBeenCalledWith("See west ");
});

it("asks browsers and password managers for no suggestions", () => {
  render(<Box value="" />);
  const box = screen.getByRole("textbox", { name: "Message" });

  for (const [name, value] of [
    ["autocomplete", "off"],
    ["autocorrect", "off"],
    ["writingsuggestions", "false"],
    ["data-1p-ignore", "true"],
    ["data-lpignore", "true"],
  ] as const) {
    expect(box.getAttribute(name), name).toBe(value);
  }
});
