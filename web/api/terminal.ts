// One pane's terminal, streamed from the daemon (docs/api.md, "Terminals"):
// its bytes arrive as binary messages and keys go back the same way; a text
// message gives the pane's size or ends the stream. A connection that drops
// opens again, and the daemon draws the screen anew on each.
import { PROTOCOL, terminalMessageSchema } from "./contracts.ts";
import { Refused } from "./pairing.ts";

// Grid is a terminal's size in cells.
export type Grid = { cols: number; rows: number };

export type TerminalState =
  | { state: "connecting" }
  | { state: "live" }
  | { state: "reconnecting"; problem: string }
  | { state: "ended"; problem?: string };

export type TerminalEvents = {
  onSize: (cols: number, rows: number) => void;
  onData: (data: Uint8Array) => void;
  onState: (state: TerminalState) => void;
};

const RETRY_MS = [500, 1000, 2000, 5000, 10_000];
// GIVE_UP is how many opens in a row may fail before the stream is ended: a
// pane that closed or a host that stopped streaming refuses every one.
const GIVE_UP = 6;

export class TerminalStream {
  #pane: string;
  #ticket: () => Promise<string>;
  #events: TerminalEvents;
  #socket?: WebSocket;
  #failures = 0;
  #timer?: ReturnType<typeof setTimeout>;
  #closed = false;
  #encoder = new TextEncoder();
  // fitted is the size the pane is asked for while the person types, sent
  // again on each connection.
  #fitted?: Grid;

  constructor(pane: string, ticket: () => Promise<string>, events: TerminalEvents) {
    this.#pane = pane;
    this.#ticket = ticket;
    this.#events = events;
    void this.#open();
  }

  // type sends keys as the pane's terminal would.
  type(data: string): void {
    this.typeBytes(this.#encoder.encode(data));
  }

  // typeBytes sends bytes that are no text, such as a mouse report's.
  typeBytes(data: Uint8Array): void {
    if (this.#socket?.readyState === WebSocket.OPEN) {
      this.#socket.send(data);
    }
  }

  // fit sizes the pane while the person types; no size gives it back.
  fit(size?: Grid): void {
    this.#fitted = size;
    this.#sendFit();
  }

  #sendFit(): void {
    if (this.#socket?.readyState === WebSocket.OPEN) {
      this.#socket.send(JSON.stringify({ type: "fit", ...this.#fitted }));
    }
  }

  redraw(): void {
    if (this.#socket?.readyState === WebSocket.OPEN) {
      this.#socket.send(JSON.stringify({ type: "redraw" }));
    }
  }

  close(): void {
    this.#closed = true;
    clearTimeout(this.#timer);
    this.#socket?.close();
  }

  async #open(): Promise<void> {
    let ticket: string;
    try {
      ticket = await this.#ticket();
    } catch (error) {
      if (error instanceof Refused) {
        this.#end(error.message);
        return;
      }
      this.#failures++;
      this.#retry(error instanceof Error ? error.message : String(error));
      return;
    }
    if (this.#closed) {
      return;
    }
    const url = new URL("/v1/terminal", location.href);
    url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
    url.searchParams.set("ticket", ticket);
    url.searchParams.set("pane", this.#pane);
    url.searchParams.set("protocol", PROTOCOL);
    const socket = new WebSocket(url);
    socket.binaryType = "arraybuffer";
    this.#socket = socket;
    let opened = false;
    let ended = false;
    socket.addEventListener("open", () => {
      opened = true;
      this.#failures = 0;
      if (this.#fitted) {
        this.#sendFit();
      }
      this.#events.onState({ state: "live" });
    });
    socket.addEventListener("message", (message: MessageEvent<ArrayBuffer | string>) => {
      if (message.data instanceof ArrayBuffer) {
        this.#events.onData(new Uint8Array(message.data));
        return;
      }
      const parsed = terminalMessageSchema.safeParse(JSON.parse(message.data));
      if (!parsed.success) {
        return;
      }
      if (parsed.data.type === "size") {
        this.#events.onSize(parsed.data.cols, parsed.data.rows);
        return;
      }
      ended = true;
      this.#end(parsed.data.reason);
    });
    socket.addEventListener("close", (closed) => {
      if (this.#closed || ended) {
        return;
      }
      if (!opened) {
        this.#failures++;
      }
      this.#retry(closed.reason || "the connection to the daemon closed");
    });
  }

  #retry(problem: string): void {
    if (this.#closed) {
      return;
    }
    if (this.#failures >= GIVE_UP) {
      this.#end(`Could not open its terminal: ${problem}`);
      return;
    }
    this.#events.onState({ state: "reconnecting", problem });
    const delay = RETRY_MS[Math.min(this.#failures, RETRY_MS.length - 1)];
    this.#timer = setTimeout(() => void this.#open(), delay);
  }

  #end(problem?: string): void {
    this.#closed = true;
    this.#socket?.close();
    this.#events.onState(problem ? { state: "ended", problem } : { state: "ended" });
  }
}
