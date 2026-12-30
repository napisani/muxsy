import { useEffect, useRef, useState } from "react";
import type { Command } from "../../extensions/contracts.ts";
import { useRegistry } from "../../extensions/registry.ts";
import { usePageKeys } from "../../hooks/usePageKeys.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { href } from "../route.ts";
import { keyLabel, matchingCommands, pressesKey } from "./commands.ts";
import styles from "./CommandPalette.module.css";

const go = (hash: string) => () => {
  location.hash = hash;
};

const builtIn: readonly Command[] = [
  { id: "muxsy.inbox", title: "Go to Inbox", run: go(href("inbox")) },
  { id: "muxsy.sessions", title: "Go to Sessions", run: go(href("sessions")) },
  {
    id: "muxsy.automations",
    title: "Go to Automations",
    run: go(href("automations")),
  },
  { id: "muxsy.home", title: "Go to Home", run: go(href("home")) },
  { id: "muxsy.settings", title: "Go to Settings", run: go(href("settings")) },
];

/**
 * Every command of the page and its plugins, found by typing. It opens with
 * Command or Control and K, and a plugin command's own key runs it directly.
 */
export function CommandPalette() {
  const { plugins } = useRegistry();
  const dialog = useRef<HTMLDialogElement>(null);
  const [typed, setTyped] = useState("");
  const [at, setAt] = useState(0);

  const commands: readonly Command[] = [
    ...builtIn,
    ...plugins.flatMap(({ id, page }) =>
      page
        ? [
            {
              id: id + ".page",
              title: "Open " + page.title,
              run: go(href("page", id)),
            },
          ]
        : [],
    ),
    ...plugins.flatMap((plugin) => plugin.commands ?? []),
  ];

  const found = matchingCommands(commands, typed);

  function open() {
    setTyped("");
    setAt(0);
    dialog.current?.showModal();
  }

  function run(command: Command | undefined) {
    if (command) {
      dialog.current?.close();
      command.run();
    }
  }

  usePageKeys((event) => {
    const command = pressesKey(event, "mod+k")
      ? { run: open }
      : commands.find(({ key }) => pressesKey(event, key));

    if (command) {
      event.preventDefault();
      command.run();
    }
  });

  useEffect(() => {
    dialog.current
      ?.querySelector(`[data-at="${at}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [at]);

  return (
    <>
      <button
        type="button"
        className={styles.open}
        aria-label="Commands"
        title="Commands (⌘/Ctrl K)"
        onClick={open}
      >
        <Icon name="search" />
      </button>
      <dialog ref={dialog} className={styles.palette} aria-label="Commands">
        <input
          type="search"
          aria-label="Find a command"
          placeholder="Find a command"
          autoComplete="off"
          value={typed}
          onChange={(event) => {
            setTyped(event.target.value);
            setAt(0);
          }}
          onKeyDown={(event) => {
            if (event.key === "ArrowDown" || event.key === "ArrowUp") {
              event.preventDefault();
              setAt(
                (current) =>
                  (current +
                    (event.key === "ArrowDown" ? 1 : -1) +
                    found.length) %
                  Math.max(found.length, 1),
              );
            } else if (event.key === "Enter") {
              event.preventDefault();
              run(found[at]);
            }
          }}
        />
        {found.length === 0 ? <p role="status">No command matches.</p> : null}
        <ul>
          {found.map((command, index) => (
            <li key={command.id}>
              <button
                type="button"
                data-at={index}
                aria-current={index === at ? "true" : undefined}
                onClick={() => run(command)}
              >
                <span>{command.title}</span>
                {command.key ? <kbd>{keyLabel(command.key)}</kbd> : null}
              </button>
            </li>
          ))}
        </ul>
      </dialog>
    </>
  );
}
