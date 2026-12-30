// A pane's live terminal: xterm.js and the stream that feeds it. It outlives
// the component that shows it, so that going back to a pane shows it at once
// and up to date, with no stream to open.
import "@xterm/xterm/css/xterm.css";
import { Effect } from "effect";
import { Terminal as Xterm, type IDisposable, type ITheme } from "@xterm/xterm";
import {
  TerminalStream,
  type PaneAddress,
  type TerminalState,
} from "../../api/terminal.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import type { WebDaemon } from "../../hooks/useDaemon.ts";
import { fitFor, fontSizeFor, LINE_HEIGHT, MAX_FONT } from "./keys.ts";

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

/** The component a terminal is shown in. */
export type TerminalView = {
  /** Scrolls the grid when it is taller than the space it has. */
  frame: HTMLElement;
  /** Holds the grid. */
  screen: HTMLElement;
  onState: (state: TerminalState) => void;
  /** Whether newer output is out of sight below. */
  onAway: (away: boolean) => void;
  onType: (data: string) => void;
};

export class PaneTerminal {
  readonly term: Xterm;
  readonly stream: TerminalStream;
  readonly #element = document.createElement("div");
  readonly #parts: IDisposable[];
  #state: TerminalState = { state: "connecting" };
  #view?: TerminalView;
  #hide?: () => void;
  #opened = false;
  #advance = 0.6;
  // Following the newest output, until the reader scrolls up.
  #pinned = true;
  // While the person types, the pane is sized to what fits here at a readable
  // font; the panel resizing sizes it again.
  #fitting = false;

  constructor(
    store: WebDaemon,
    readonly address: PaneAddress,
  ) {
    this.term = new Xterm({
      fontSize: MAX_FONT,
      lineHeight: LINE_HEIGHT,
      scrollback: 1000,
      disableStdin: true,
      cursorBlink: false,
    });

    this.stream = new TerminalStream(address, () => store.ticket(), {
      onSize: (cols, rows) => {
        this.term.resize(cols, rows);
        this.#fit();
      },
      onData: (data) => this.term.write(data, this.#follow),
      onState: (state) => {
        this.#state = state;
        this.#view?.onState(state);
      },
    });

    this.#parts = [
      ...swallowQueries(this.term),
      this.term.onScroll(this.#updateAway),
      this.term.onData((data) => this.#view?.onType(data)),
      this.term.onBinary((data) =>
        this.stream.typeBytes(
          Uint8Array.from(data, (character) => character.charCodeAt(0)),
        ),
      ),
    ];
  }

  get ended(): boolean {
    return this.#state.state === "ended";
  }

  show(view: TerminalView): void {
    const { frame, screen } = view;
    this.#view = view;
    this.#pinned = true;
    screen.append(this.#element);
    const cancelFont = this.#opened ? undefined : this.#open(screen);

    const scrolled = () => {
      this.#pinned =
        frame.scrollHeight - frame.scrollTop - frame.clientHeight < 8;
      this.#updateAway();
    };

    // An oversized grid and xterm's history are consecutive parts of one scroll.
    const panGrid = (event: WheelEvent) => {
      const { viewportY, baseY } = this.term.buffer.active;

      if (
        event.ctrlKey ||
        event.deltaY === 0 ||
        viewportY < baseY ||
        (this.#fitting && this.term.modes.mouseTrackingMode !== "none")
      ) {
        return;
      }

      const remaining =
        frame.scrollHeight - frame.clientHeight - frame.scrollTop;

      if (event.deltaY < 0 ? frame.scrollTop > 0 : remaining > 0) {
        event.stopPropagation();
      }
    };

    let cancelRefit: (() => void) | undefined;

    const resized = new ResizeObserver(() => {
      this.#fit();

      if (this.#fitting) {
        cancelRefit?.();
        cancelRefit = mountEffect(
          Effect.sleep(250).pipe(
            // The person may have stopped, or the page hidden, while this waited.
            Effect.andThen(Effect.sync(() => this.typing(this.#fitting))),
          ),
        );
      }
    });

    frame.addEventListener("wheel", panGrid, { capture: true, passive: true });
    frame.addEventListener("scroll", scrolled, { passive: true });
    resized.observe(frame);

    this.#hide = () => {
      cancelFont?.();
      cancelRefit?.();
      resized.disconnect();
      frame.removeEventListener("wheel", panGrid, true);
      frame.removeEventListener("scroll", scrolled);
    };

    view.onState(this.#state);
    this.#fit();
    this.toLatest();
  }

  /** Leaves the component, still following the pane. */
  hide(): void {
    this.typing(false);
    this.#hide?.();
    this.#view = undefined;
    this.#element.remove();
  }

  dispose(): void {
    this.hide();
    this.#parts.forEach((part) => part.dispose());
    this.stream.close();
    this.term.dispose();
  }

  toLatest(): void {
    const frame = this.#view?.frame;
    this.term.scrollToBottom();
    frame?.scrollTo({ top: frame.scrollHeight });
    this.#pinned = true;
    this.#updateAway();
  }

  /** Takes the pane's size and the keyboard while the person types, and gives both back. */
  typing(on: boolean): void {
    this.#fitting = on;
    this.term.options.disableStdin = !on;
    tabStop(this.term, on);

    if (!on) {
      this.stream.fit();

      return;
    }

    const frame = this.#view?.frame;
    const padding = 16;

    if (
      !frame ||
      frame.clientWidth <= padding ||
      frame.clientHeight <= padding
    ) {
      return;
    }

    this.stream.fit(
      fitFor(
        frame.clientWidth - padding,
        frame.clientHeight - padding,
        this.#advance,
        frame.clientWidth < 600 ? 12 : MAX_FONT,
      ),
    );
  }

  /** Draws the terminal for the first time, which needs the page's styles, and returns how to stop waiting for its font. */
  #open(screen: HTMLElement): () => void {
    const style = getComputedStyle(screen);

    const fallbackFont =
      style.getPropertyValue("--font-mono-fallback").trim() || "monospace";

    const fontFamily =
      style.getPropertyValue("--font-mono").trim() || fallbackFont;

    this.term.options.theme = themeOf(style);
    this.term.options.fontFamily = fallbackFont;
    this.#advance = advanceOf(fallbackFont);
    this.term.open(this.#element);
    tabStop(this.term, false);
    this.#opened = true;

    // xterm caches cell measurements, so change its font only after it loads.
    return mountEffect(
      Effect.tryPromise(() =>
        document.fonts.load(`400 ${MAX_FONT}px ${fontFamily}`),
      ).pipe(
        Effect.map((faces) => {
          if (faces.length === 0) {
            return;
          }

          this.term.options.fontFamily = fontFamily;
          this.#advance = advanceOf(fontFamily);
          this.#fit();

          if (this.#fitting) {
            this.typing(true);
          }
        }),
        Effect.ignore,
      ),
    );
  }

  #updateAway = () => {
    const { viewportY, baseY } = this.term.buffer.active;
    this.#view?.onAway(!this.#pinned || viewportY < baseY);
  };

  #follow = () => {
    const frame = this.#view?.frame;

    if (frame && this.#pinned) {
      frame.scrollTop = frame.scrollHeight;
    }

    this.#updateAway();
  };

  #fit(): void {
    const frame = this.#view?.frame;

    // Unseen, there is nothing to measure against.
    if (!frame) {
      return;
    }

    const size = fontSizeFor(frame.clientWidth, this.term.cols, this.#advance);

    if (this.term.options.fontSize !== size) {
      this.term.options.fontSize = size;
    }

    this.#follow();
  }
}
