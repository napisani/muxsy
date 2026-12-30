import type { Command } from "../../extensions/contracts.ts";

type KeyPress = Pick<
  KeyboardEvent,
  "key" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey"
>;

/**
 * Whether a key press is the one a command names, such as "mod+shift+d".
 * `mod` is Command on a Mac keyboard and Control on any other; a key press
 * with a modifier the command does not name is not it.
 */
export function pressesKey(press: KeyPress, key: string | undefined): boolean {
  if (!key) {
    return false;
  }

  const parts = key.toLowerCase().split("+");
  const named = parts.at(-1);
  const has = (modifier: string) => parts.slice(0, -1).includes(modifier);

  return (
    press.key.toLowerCase() === named &&
    (press.metaKey || press.ctrlKey) === has("mod") &&
    press.shiftKey === has("shift") &&
    press.altKey === has("alt")
  );
}

/** The commands whose title has every word of what was typed, in their own order. */
export function matchingCommands(
  commands: readonly Command[],
  typed: string,
): readonly Command[] {
  const words = typed.toLowerCase().split(/\s+/).filter(Boolean);

  return commands.filter(({ title }) =>
    words.every((word) => title.toLowerCase().includes(word)),
  );
}

/** How a command's key reads beside its title. */
export function keyLabel(key: string | undefined): string {
  return (key ?? "")
    .split("+")
    .map((part) => (part === "mod" ? "⌘/Ctrl" : part))
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(" ");
}
