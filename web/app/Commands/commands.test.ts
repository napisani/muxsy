import { expect, it } from "bun:test";
import { keyLabel, matchingCommands, pressesKey } from "./commands.ts";

const press = (key: string, held: string[] = []) => ({
  key,
  metaKey: held.includes("meta"),
  ctrlKey: held.includes("ctrl"),
  shiftKey: held.includes("shift"),
  altKey: held.includes("alt"),
});

it("runs a command only on exactly the key it names", () => {
  expect(pressesKey(press("d", ["meta", "shift"]), "mod+shift+d")).toBe(true);
  expect(pressesKey(press("D", ["ctrl", "shift"]), "mod+shift+d")).toBe(true);
  expect(pressesKey(press("d", ["meta"]), "mod+shift+d")).toBe(false);
  expect(pressesKey(press("d", ["meta", "shift", "alt"]), "mod+shift+d")).toBe(
    false,
  );
  expect(pressesKey(press("d"), "d")).toBe(true);
  expect(pressesKey(press("d", ["ctrl"]), "d")).toBe(false);
  expect(pressesKey(press("d"), undefined)).toBe(false);
});

it("finds commands by any words of their titles", () => {
  const run = () => undefined;

  const commands = [
    { id: "a", title: "Go to Inbox", run },
    { id: "b", title: "Open Deploys", run },
    { id: "c", title: "Deploys: retry the last one", run },
  ];

  const titles = (typed: string) =>
    matchingCommands(commands, typed).map(({ id }) => id);

  expect(titles("")).toEqual(["a", "b", "c"]);
  expect(titles("deploys")).toEqual(["b", "c"]);
  expect(titles("retry dep")).toEqual(["c"]);
  expect(titles("nothing")).toEqual([]);
  expect(keyLabel("mod+shift+d")).toBe("⌘/Ctrl Shift D");
});
