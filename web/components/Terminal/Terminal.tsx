// A pane's live terminal, drawn by xterm.js, which the page loads only when
// one opens. It shows the pane at the pane's own size, the font scaled to fit,
// and types only once the person asks to.
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { PaneAddress, TerminalState } from "../../api/terminal.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { arrowKey, withCtrl, type Arrow } from "./keys.ts";
import type { PaneTerminal } from "./paneTerminal.ts";
import { keepTerminal, takeTerminal } from "./recentTerminals.ts";
import styles from "./Terminal.module.css";

const arrows: { arrow: Arrow; label: string }[] = [
  { arrow: "left", label: "←" },
  { arrow: "down", label: "↓" },
  { arrow: "up", label: "↑" },
  { arrow: "right", label: "→" },
];

function stateNote(state: TerminalState): string | undefined {
  switch (state.state) {
    case "connecting":
      return "Opening its terminal…";
    case "reconnecting":
      return `Reconnecting: ${state.problem}`;
    case "ended":
      return state.problem ?? "The pane closed.";
    default:
      return undefined;
  }
}

export function Terminal({
  host,
  pane,
  label,
}: PaneAddress & { label: string }) {
  const store = useDaemonStore();
  const frame = useRef<HTMLDivElement>(null);
  const screen = useRef<HTMLDivElement>(null);

  const live = useRef<PaneTerminal>(null);
  const ctrlHeld = useRef(false);
  const [state, setState] = useState<TerminalState>({ state: "connecting" });
  const [typing, setTyping] = useState(false);
  const [ctrl, setCtrl] = useState(false);
  const [opening, setOpening] = useState(0);
  const [away, setAway] = useState(false);

  // Before the page paints, so a terminal still open never shows as opening.
  useLayoutEffect(() => {
    if (!screen.current || !frame.current) {
      return;
    }

    const terminal = takeTerminal(store, { host, pane });
    live.current = terminal;

    terminal.show({
      frame: frame.current,
      screen: screen.current,
      onState: setState,
      onAway: setAway,
      onType: (data) => {
        if (ctrlHeld.current) {
          ctrlHeld.current = false;
          setCtrl(false);
          terminal.stream.type(withCtrl(data));

          return;
        }

        terminal.stream.type(data);
      },
    });

    return () => {
      live.current = null;
      keepTerminal(store, terminal);
    };
  }, [host, pane, store, opening]);

  useEffect(() => {
    const terminal = live.current;

    if (!terminal) {
      return;
    }

    // A phone keeps a suspended page's stream open, and with it the pane's size.
    const typeWhileShown = () => terminal.typing(typing && !document.hidden);

    typeWhileShown();
    document.addEventListener("visibilitychange", typeWhileShown);

    if (typing) {
      terminal.term.focus();
    } else {
      terminal.term.blur();
    }

    return () =>
      document.removeEventListener("visibilitychange", typeWhileShown);
  }, [typing, opening]);

  // A phone opens its keyboard only for focus a tap gives.
  const startTyping = () => {
    const terminal = live.current;

    if (terminal) {
      terminal.toLatest();
      terminal.term.options.disableStdin = false;
      terminal.term.focus();
    }

    setTyping(true);
  };

  const press = (data: string) => {
    live.current?.stream.type(data);
    live.current?.term.focus();
  };

  const pressArrow = (arrow: Arrow) =>
    press(
      arrowKey(
        arrow,
        live.current?.term.modes.applicationCursorKeysMode ?? false,
      ),
    );

  const toggleCtrl = () => {
    ctrlHeld.current = !ctrl;
    setCtrl(!ctrl);
    live.current?.term.focus();
  };

  const note = stateNote(state);
  const ended = state.state === "ended";

  return (
    <div className={styles.terminal}>
      <div className={styles.bar}>
        <span className={styles.status} role="status">
          {note ??
            (typing
              ? "Typing into the pane"
              : "Live · select Type to use the pane")}
        </span>
        {away ? (
          <button
            type="button"
            className={styles.action}
            onClick={() => live.current?.toLatest()}
          >
            Jump to latest
          </button>
        ) : null}
        {ended ? (
          <button
            type="button"
            className={styles.action}
            onClick={() => setOpening((count) => count + 1)}
          >
            Open again
          </button>
        ) : (
          <button
            type="button"
            className={styles.action}
            aria-pressed={typing}
            onClick={typing ? () => setTyping(false) : startTyping}
          >
            {typing ? "Stop typing" : "Type"}
          </button>
        )}
      </div>
      {/* The Type button is the keyboard's way in; a click on the screen is a pointer's. */}
      <div
        ref={frame}
        className={styles.frame}
        role="region"
        aria-label={label}
        onClick={typing || ended ? undefined : startTyping}
      >
        <div
          ref={screen}
          className={ended ? styles.endedScreen : styles.screen}
        />
      </div>
      {typing && !ended ? (
        // A key keeps focus in the terminal, so a phone keeps its keyboard up.
        <div
          className={styles.keys}
          role="group"
          aria-label="Keys"
          onPointerDown={(event) => event.preventDefault()}
          onMouseDown={(event) => event.preventDefault()}
        >
          <button type="button" onClick={() => press("\u001b")}>
            Esc
          </button>
          <button type="button" onClick={() => press("\t")}>
            Tab
          </button>
          <button type="button" aria-pressed={ctrl} onClick={toggleCtrl}>
            Ctrl
          </button>
          {arrows.map(({ arrow, label: name }) => (
            <button
              key={arrow}
              type="button"
              aria-label={arrow}
              onClick={() => pressArrow(arrow)}
            >
              {name}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}
