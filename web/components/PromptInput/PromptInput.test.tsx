import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "bun:test";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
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
