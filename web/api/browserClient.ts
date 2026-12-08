import type { z } from "zod";
import { Method, helloSchema, subscribeResultSchema, uiSettingsSchema, type DaemonEvent, type Hello, type SessionList } from "./contracts.ts";
import { Mirror } from "./mirror.ts";
import { Refused, buyTicket, fetchWithin, pair, storedPairing } from "./pairing.ts";
import { RpcSocket, type JsonValue } from "./rpc.ts";

export type BrowserUpdate =
  | { kind: "unpaired"; refused: boolean }
  | { kind: "connecting" }
  | { kind: "offline"; problem: string }
  | { kind: "connected"; hello: Hello; list: SessionList }
  | { kind: "sessions"; list: SessionList };

export type BrowserClientOptions = {
  /** Use a key specific to the app. Apps on the same origin trust each other. */
  storageKey: string;
  /** App-specific reads may run before publishing the initial list. */
  prepare?: (connection: { rpc: RpcSocket; hello: Hello; signal: AbortSignal }) => Promise<void>;
  update: (update: BrowserUpdate) => void;
  /** Live notices such as automation.changed, which don't change the list. */
  onEvent?: (event: DaemonEvent) => void;
};

const FIRST_RETRY_MS = 1000;
const MAX_RETRY_MS = 15_000;
const KEEPALIVE_INTERVAL_MS = 30_000;
const KEEPALIVE_TIMEOUT_MS = 5_000;

async function watchConnection(socket: RpcSocket, signal: AbortSignal): Promise<string> {
  const interrupted = Promise.withResolvers<string>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let finished = false;
  const stop = () => interrupted.resolve("observation stopped");
  const scheduleProbe = () => {
    if (finished || signal.aborted) {
      return;
    }
    timer = setTimeout(() => {
      // A small read on this socket checks both directions without fetching all sessions.
      void socket.call(Method.uiGet, { ui: "muxsy-client-health" }, uiSettingsSchema, KEEPALIVE_TIMEOUT_MS)
        .then(scheduleProbe, interrupted.reject);
    }, KEEPALIVE_INTERVAL_MS);
  };
  signal.addEventListener("abort", stop, { once: true });
  if (signal.aborted) {
    stop();
  }
  scheduleProbe();
  try {
    // A dead connection might never finish the WebSocket close handshake.
    return await Promise.race([socket.closed(), interrupted.promise]);
  } finally {
    finished = true;
    clearTimeout(timer);
    signal.removeEventListener("abort", stop);
  }
}

/** Connects a paired app to its own daemon, keeping its session list current. */
export class BrowserClient {
  #options: BrowserClientOptions;
  #run?: AbortController;
  #pairing?: AbortController;
  #socket?: RpcSocket;
  #ready?: RpcSocket;
  #timer?: ReturnType<typeof setTimeout>;
  #mirror?: Mirror;
  #generation?: string;

  constructor(options: BrowserClientOptions) {
    this.#options = options;
  }

  /** Uses a saved pairing if available. Call stop when the app is done. */
  start(): void {
    if (this.#run) {
      return;
    }
    const run = new AbortController();
    this.#run = run;
    this.#options.update({ kind: "connecting" });
    void this.#connect(run.signal, FIRST_RETRY_MS);
  }

  /** Cancels pending pairing and stops observation without forgetting saved credentials. */
  stop(): void {
    this.#pairing?.abort();
    this.#pairing = undefined;
    this.#stopWatching();
  }

  #stopWatching(): void {
    this.#run?.abort();
    this.#run = undefined;
    clearTimeout(this.#timer);
    this.#socket?.close();
    this.#socket = undefined;
    this.#ready = undefined;
  }

  /** Accepts a fresh code and starts watching. Stopped or superseded attempts have no effect. */
  async pairWith(code: string): Promise<void> {
    this.#pairing?.abort();
    const attempt = new AbortController();
    this.#pairing = attempt;
    try {
      const pairing = await pair(code, attempt.signal);
      if (!attempt.signal.aborted) {
        localStorage.setItem(this.#options.storageKey, JSON.stringify(pairing));
        this.#stopWatching();
        this.start();
      }
    } catch (error) {
      if (!attempt.signal.aborted) {
        throw error;
      }
    } finally {
      if (this.#pairing === attempt) {
        this.#pairing = undefined;
      }
    }
  }

  /** Calls a method on the live connection; writes are never retried. */
  async call<T extends z.ZodType>(method: string, params: JsonValue, schema: T, timeoutMs?: number): Promise<z.output<T>> {
    if (!this.#ready) {
      throw new Error("Not connected to the daemon.");
    }
    return this.#ready.call(method, params, schema, timeoutMs);
  }

  /** Buys a separate one-use ticket, for example for a terminal stream. */
  async ticket(): Promise<string> {
    const pairing = storedPairing(this.#options.storageKey);
    if (!pairing) {
      throw new Refused("this browser is not paired");
    }
    return buyTicket(pairing);
  }

  async #connect(signal: AbortSignal, wait: number): Promise<void> {
    if (signal.aborted) {
      return;
    }
    const { storageKey, prepare, update } = this.#options;
    const pairing = storedPairing(storageKey);
    if (!pairing) {
      this.#stopWatching();
      update({ kind: "unpaired", refused: false });
      return;
    }
    let socket: RpcSocket | undefined;
    let problem: string;
    try {
      const ticket = await buyTicket(pairing, signal);
      if (signal.aborted) {
        return;
      }
      socket = new RpcSocket(ticket);
      this.#socket = socket;
      await socket.opened();
      const hello = await fetchWithin("/v1/hello", { signal }, async (response) => {
        if (!response.ok) {
          throw new Error(`/v1/hello: ${response.status}`);
        }
        return helloSchema.parse(await response.json());
      });
      if (signal.aborted) {
        return;
      }
      await prepare?.({ rpc: socket, hello, signal });
      if (signal.aborted) {
        return;
      }
      const list = await this.#subscribe(socket, signal);
      if (!list) {
        return;
      }
      this.#ready = socket;
      wait = FIRST_RETRY_MS;
      update({ kind: "connected", hello, list });
      problem = await watchConnection(socket, signal);
    } catch (error) {
      if (signal.aborted) {
        return;
      }
      if (error instanceof Refused && storedPairing(storageKey)?.token === pairing.token) {
        localStorage.removeItem(storageKey);
        this.#mirror = undefined;
        this.#generation = undefined;
        this.#stopWatching();
        update({ kind: "unpaired", refused: true });
        return;
      }
      problem = error instanceof Error ? error.message : String(error);
    } finally {
      if (this.#socket === socket) {
        this.#socket = undefined;
        this.#ready = undefined;
        socket?.close();
      }
    }
    if (signal.aborted) {
      return;
    }
    update({ kind: "offline", problem });
    if (!signal.aborted) {
      this.#timer = setTimeout(() => void this.#connect(signal, Math.min(wait * 2, MAX_RETRY_MS)), wait);
    }
  }

  async #subscribe(socket: RpcSocket, signal: AbortSignal): Promise<SessionList | undefined> {
    const resume = this.#mirror && this.#generation ? { after: this.#mirror.seq, generation: this.#generation } : {};
    const subscribed = await socket.call(Method.subscribe, resume, subscribeResultSchema);
    if (signal.aborted) {
      return undefined;
    }
    let mirror = this.#mirror;
    if (subscribed.list) {
      mirror = new Mirror(subscribed.list, subscribed.seq);
    } else if (!mirror || subscribed.generation !== this.#generation) {
      throw new Error("the daemon did not send an initial session list");
    }
    for (const event of subscribed.events) {
      mirror.apply(event);
    }
    this.#mirror = mirror;
    this.#generation = subscribed.generation;
    socket.onEvent = (event) => {
      if (signal.aborted || this.#socket !== socket || event.seq <= mirror.seq) {
        return;
      }
      if (mirror.apply(event)) {
        this.#options.update({ kind: "sessions", list: mirror.list });
      }
      this.#options.onEvent?.(event);
    };
    return mirror.list;
  }
}
