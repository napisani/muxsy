import { Effect } from "effect";
// A pane's live terminal, drawn by xterm.js, which the page loads only when
// one opens. It shows the pane at the pane's own size, the font scaled to fit,
// and types only once the person asks to.
import "@xterm/xterm/css/xterm.css";
import { Terminal as Xterm, type IDisposable, type ITheme } from "@xterm/xterm";
import { useEffect, useRef, useState } from "react";
import { TerminalStream, type TerminalState } from "../../api/terminal.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import {
  arrowKey,
  fitFor,
  fontSizeFor,
  LINE_HEIGHT,
  MAX_FONT,
  withCtrl,
  type Arrow,
} from "./keys.ts";
import styles from "./Terminal.module.css";

const ansiNames = [
  "black",
  "red",
  "green",
  "yellow",
  "blue",
  "magenta",
  "cyan",
  "white",
  "brightBlack",
  "brightRed",
  "brightGreen",
  "brightYellow",
  "brightBlue",
  "brightMagenta",
  "brightCyan",
  "brightWhite",
] as const;

// themeOf reads the page's tokens, which xterm.js needs as colors.
function themeOf(style: CSSStyleDeclaration): ITheme {
  const token = (name: string) => style.getPropertyValue(name).trim();

  const theme: ITheme = {
    background: token("--color-well"),
    foreground: token("--color-screen-text"),
    cursor: token("--color-text-strong"),
    cursorAccent: token("--color-well"),
    selectionBackground: token("--color-rule-strong"),
  };

  ansiNames.forEach((name, index) => {
    theme[name] = token(`--ansi-${index}`);
  });

  return theme;
}

// advanceOf is a column's width per pixel of font.
function advanceOf(fontFamily: string): number {
  const context = document.createElement("canvas").getContext("2d");

  if (!context) {
    return 0.6;
  }

  context.font = `100px ${fontFamily}`;

  return context.measureText("M").width / 100;
}

// tabStop keeps Tab out of a terminal nobody types in: xterm.js takes the key
// there, and focus could not leave again.
function tabStop(term: Xterm, typing: boolean) {
  if (term.textarea) {
    term.textarea.tabIndex = typing ? 0 : -1;
  }
}

// swallowQueries keeps the page's terminal from answering what the program
// asks its terminal: the pane's own terminal answers, and a second answer
// would be typed into the pane.
function swallowQueries(term: Xterm): IDisposable[] {
  const parser = term.parser;
  const swallow = () => true;

  return [
    parser.registerCsiHandler({ final: "c" }, swallow),
    parser.registerCsiHandler({ prefix: ">", final: "c" }, swallow),
    parser.registerCsiHandler({ prefix: "=", final: "c" }, swallow),
    parser.registerCsiHandler({ final: "n" }, swallow),
    parser.registerCsiHandler({ prefix: "?", final: "n" }, swallow),
    parser.registerCsiHandler({ intermediates: "$", final: "p" }, swallow),
    parser.registerCsiHandler(
      { prefix: "?", intermediates: "$", final: "p" },
      swallow,
    ),
    parser.registerCsiHandler({ final: "t" }, swallow),
    parser.registerCsiHandler({ prefix: ">", final: "q" }, swallow),
    parser.registerCsiHandler({ prefix: "?", final: "u" }, swallow),
    // Focus reports would tell the program the page's focus, not the desk's.
    parser.registerCsiHandler(
      { prefix: "?", final: "h" },
      (params) => params.length > 0 && params.every((param) => param === 1004),
    ),
    parser.registerDcsHandler({ intermediates: "$", final: "q" }, swallow),
    parser.registerDcsHandler({ intermediates: "+", final: "q" }, swallow),
    ...[4, 10, 11, 12].map((code) =>
      parser.registerOscHandler(code, (data) => data.includes("?")),
    ),
  ];
}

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
}: {
  host: string;
  pane: string;
  label: string;
}) {
  const store = useDaemonStore();
  const frame = useRef<HTMLDivElement>(null);
  const screen = useRef<HTMLDivElement>(null);

  const live = useRef<{
    term: Xterm;
    stream: TerminalStream;
    fitTo: (wanted: boolean) => void;
  } | null>(null);

  const ctrlHeld = useRef(false);
  const [state, setState] = useState<TerminalState>({ state: "connecting" });
  const [typing, setTyping] = useState(false);
  const [ctrl, setCtrl] = useState(false);
  const [opening, setOpening] = useState(0);
  const [away, setAway] = useState(false);

  useEffect(() => {
    const element = screen.current;
    const outer = frame.current;

    if (!element || !outer) {
      return;
    }

    const style = getComputedStyle(element);

    const fallbackFont =
      style.getPropertyValue("--font-mono-fallback").trim() || "monospace";

    const fontFamily =
      style.getPropertyValue("--font-mono").trim() || fallbackFont;

    const term = new Xterm({
      theme: themeOf(style),
      fontFamily: fallbackFont,
      fontSize: MAX_FONT,
      lineHeight: LINE_HEIGHT,
      scrollback: 1000,
      disableStdin: true,
      cursorBlink: false,
    });

    term.open(element);
    tabStop(term, false);
    const handlers = swallowQueries(term);
    let advance = advanceOf(fallbackFont);
    let framePinned = true;

    const updateAway = () => {
      const { viewportY, baseY } = term.buffer.active;
      setAway(!framePinned || viewportY < baseY);
    };

    const follow = () => {
      if (framePinned) {
        outer.scrollTop = outer.scrollHeight;
      }

      updateAway();
    };

    const scrolled = () => {
      framePinned =
        outer.scrollHeight - outer.scrollTop - outer.clientHeight < 8;
      updateAway();
    };

    // An oversized grid and xterm's history are consecutive parts of one scroll.
    const panGrid = (event: WheelEvent) => {
      const { viewportY, baseY } = term.buffer.active;

      if (
        event.ctrlKey ||
        event.deltaY === 0 ||
        viewportY < baseY ||
        (fitting && term.modes.mouseTrackingMode !== "none")
      ) {
        return;
      }

      const remaining =
        outer.scrollHeight - outer.clientHeight - outer.scrollTop;

      if (event.deltaY < 0 ? outer.scrollTop > 0 : remaining > 0) {
        event.stopPropagation();
      }
    };

    outer.addEventListener("wheel", panGrid, { capture: true, passive: true });
    outer.addEventListener("scroll", scrolled, { passive: true });
    const bufferScroll = term.onScroll(updateAway);

    const fit = () => {
      const size = fontSizeFor(outer.clientWidth, term.cols, advance);

      if (term.options.fontSize !== size) {
        term.options.fontSize = size;
      }

      follow();
    };

    setState({ state: "connecting" });
    setAway(false);

    const stream = new TerminalStream({ host, pane }, () => store.ticket(), {
      onSize: (cols, rows) => {
        term.resize(cols, rows);
        fit();
      },
      onData: (data) => term.write(data, follow),
      onState: setState,
    });

    const send = (data: string) => {
      if (ctrlHeld.current) {
        ctrlHeld.current = false;
        setCtrl(false);
        stream.type(withCtrl(data));

        return;
      }

      stream.type(data);
    };

    const typed = term.onData(send);

    const binary = term.onBinary((data) =>
      stream.typeBytes(
        Uint8Array.from(data, (character) => character.charCodeAt(0)),
      ),
    );

    // While the person types, the pane is sized to what fits here at a
    // readable font; the panel resizing sizes it again.
    let fitting = false;
    let cancelRefit: (() => void) | undefined;

    const fitTo = (wanted: boolean) => {
      fitting = wanted;
      const padding = 16;

      if (
        wanted &&
        (outer.clientWidth <= padding || outer.clientHeight <= padding)
      ) {
        return;
      }

      stream.fit(
        wanted
          ? fitFor(
              outer.clientWidth - padding,
              outer.clientHeight - padding,
              advance,
              outer.clientWidth < 600 ? 12 : MAX_FONT,
            )
          : undefined,
      );
    };

    const resized = new ResizeObserver(() => {
      fit();

      if (fitting) {
        cancelRefit?.();
        cancelRefit = mountEffect(
          Effect.sleep(250).pipe(
            Effect.andThen(Effect.sync(() => fitTo(true))),
          ),
        );
      }
    });

    resized.observe(outer);
    live.current = { term, stream, fitTo };

    // xterm caches cell measurements, so change its font only after it loads.
    const cancelFont = mountEffect(
      Effect.tryPromise(() =>
        document.fonts.load(`400 ${MAX_FONT}px ${fontFamily}`),
      ).pipe(
        Effect.map((faces) => {
          if (faces.length === 0) {
            return;
          }

          term.options.fontFamily = fontFamily;
          advance = advanceOf(fontFamily);
          fit();

          if (fitting) {
            fitTo(true);
          }
        }),
        Effect.ignore,
      ),
    );

    return () => {
      cancelFont();
      cancelRefit?.();
      outer.removeEventListener("wheel", panGrid, true);
      outer.removeEventListener("scroll", scrolled);
      resized.disconnect();
      bufferScroll.dispose();
      typed.dispose();
      binary.dispose();
      handlers.forEach((handler) => handler.dispose());
      stream.close();
      term.dispose();
      live.current = null;
    };
  }, [host, pane, store, opening]);

  useEffect(() => {
    const current = live.current;

    if (!current) {
      return;
    }

    current.term.options.disableStdin = !typing;
    tabStop(current.term, typing);
    current.fitTo(typing);

    if (typing) {
      current.term.focus();
    } else {
      current.term.blur();
    }
  }, [typing, opening]);

  const jumpToLatest = () => {
    live.current?.term.scrollToBottom();
    frame.current?.scrollTo({ top: frame.current.scrollHeight });
    setAway(false);
  };

  // A phone opens its keyboard only for focus a tap gives.
  const startTyping = () => {
    jumpToLatest();
    const current = live.current;

    if (current) {
      current.term.options.disableStdin = false;
      current.term.focus();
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
            onClick={jumpToLatest}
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
