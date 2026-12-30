import { Fragment } from "react";
import { StatusIcons } from "../components/StateIcon/StateIcon.tsx";
import { useRegistry } from "../extensions/registry.ts";
import { usePageKeys } from "../hooks/usePageKeys.ts";
import styles from "./AppShell.module.css";

/** The lamp column's states, by the picker's glyph for each. */
const lamps = [
  ["💬", "Asking a question"],
  ["✋", "Waiting for approval"],
  ["⏸", "Waiting on something on its screen"],
  ["🤖", "Working"],
  ["✅", "Finished"],
  ["❌", "Failed"],
  ["⏹", "Stopped"],
  ["❔", "State not known"],
] as const;

function openHelp(trigger?: HTMLButtonElement) {
  const menu = trigger?.closest<HTMLElement>(":popover-open");

  // showModal closes auto popovers. Return focus to a control that will still be visible.
  if (menu) {
    const opener = [
      ...document.querySelectorAll<HTMLButtonElement>("button[popovertarget]"),
    ].find((button) => button.popoverTargetElement === menu);

    menu.hidePopover();
    opener?.focus();
  }

  document.querySelector<HTMLDialogElement>("#muxsy-help")?.showModal();
}

export function HelpDialog() {
  const { views } = useRegistry();

  usePageKeys((event) => {
    if (
      event.key === "?" &&
      !event.metaKey &&
      !event.ctrlKey &&
      !event.altKey
    ) {
      event.preventDefault();
      openHelp();
    }
  });

  return (
    <dialog
      className={styles.help}
      aria-labelledby="help-title"
      id="muxsy-help"
    >
      <form method="dialog">
        <h2 id="help-title">Help and shortcuts</h2>
        <button type="submit">Close</button>
      </form>
      <h3>Answer or message?</h3>
      <p>
        In Text, Answer types into the waiting screen. A changed question needs
        a fresh check. Send queues a message between turns, including any
        annotations.
      </p>
      <p>
        Enter submits. Shift+Enter adds a line. If input is unconfirmed, check
        Terminal before trying again.
      </p>
      <h3>Inbox marks</h3>
      <p>
        Seen clears the current unread or failed result. Settle hides the agent
        until its state changes, without stopping it. Show snoozed or settled
        agents to Unsettle.
      </p>
      <p>
        Snooze hides it for an hour or until it asks again. Pin keeps it
        prominent.
      </p>
      <h3>Reading a row</h3>
      <dl className={styles.legend}>
        {lamps.map(([glyph, meaning]) => (
          <Fragment key={glyph}>
            <dt aria-hidden="true">
              <StatusIcons icons={[glyph]} label={meaning} />
            </dt>
            <dd>{meaning}</dd>
          </Fragment>
        ))}
      </dl>
      <p>
        Under the name, a review shows its number in its state’s color and one
        mark for its checks. It says changes or review only when it waits on
        you. The session’s Work chip spells out the rest, with the edits and
        commits only that machine has.
      </p>
      <h3>Outside text fields and dialogs</h3>
      <dl>
        <dt>Shift+N</dt>
        <dd>Next waiting agent in Inbox</dd>
        <dt>Shift+R</dt>
        <dd>Focus the Inbox reply in Text</dd>
        {[...views].map(([id, view]) =>
          view.help ? (
            <div key={id}>
              <dt>{view.title}</dt>
              <dd>{view.help}</dd>
            </div>
          ) : null,
        )}
        <dt>?</dt>
        <dd>Open help</dd>
        <dt>Esc</dt>
        <dd>Close the active menu or dialog</dd>
      </dl>
    </dialog>
  );
}

export function HelpButton({ inHeader = false }: { inHeader?: boolean }) {
  return (
    <button
      type="button"
      className={inHeader ? styles.settings : undefined}
      aria-label="Help and shortcuts"
      aria-haspopup="dialog"
      title="Help and shortcuts (?)"
      onClick={(event) => openHelp(event.currentTarget)}
    >
      {inHeader ? "?" : "Help and shortcuts"}
    </button>
  );
}
