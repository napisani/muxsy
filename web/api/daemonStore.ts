// The page's one connection to its daemon, as a store React reads with
// useSyncExternalStore: whether it is paired and live, every host's list kept
// current by the subscription, and the settings this client keeps.
import { z } from "zod";
import { BrowserClient, type BrowserClientOptions, type BrowserUpdate } from "./browserClient.ts";
import { Event, Method, uiSettingsSchema, type SessionList } from "./contracts.ts";
import { configuredPreferences, uiConfigSchema } from "../model/preferences.ts";
import { Refused } from "./pairing.ts";
import type { JsonValue } from "./rpc.ts";

// The name this client keeps its settings under, beside the picker's.
export const UI = "web";

export type Connection =
  | { state: "unpaired"; problem?: string }
  | { state: "connecting" }
  | { state: "live" }
  | { state: "offline"; problem: string };

export type DaemonSnapshot = {
  connection: Connection;
  // list is the last one known, kept while the connection is down.
  list?: SessionList;
  // self is the daemon's host name, which its own rows list as local.
  self?: string;
  // terminals is whether the host's own panes stream live.
  terminals?: boolean;
  // automations counts the daemon's automation changes, for a page that
  // lists automations to read them again.
  automations: number;
  settings: Record<string, string>;
};

export class DaemonStore {
  #snapshot: DaemonSnapshot = { connection: { state: "connecting" }, settings: {}, automations: 0 };
  #listeners = new Set<() => void>();
  #client: BrowserClient;
  #preparedSettings: Record<string, string> = {};
  #version?: string;
  #reload: () => void;
  // writes are each setting's last ui.set, so the next waits for it, and
  // latest is the value each setting should end on.
  #writes = new Map<string, Promise<void>>();
  #latest = new Map<string, string>();

  constructor(reload: () => void = () => location.reload()) {
    this.#reload = reload;
    this.#client = new BrowserClient({
      storageKey: "muxsy.pairing",
      prepare: this.#prepare,
      update: (update) => this.#applyUpdate(update),
      onEvent: (event) => {
        if (event.type === Event.automationChanged) {
          this.#set({ automations: this.#snapshot.automations + 1 });
        }
      },
    });
  }

  subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };

  snapshot = (): DaemonSnapshot => this.#snapshot;

  #set(change: Partial<DaemonSnapshot>): void {
    this.#snapshot = { ...this.#snapshot, ...change };
    for (const listener of this.#listeners) {
      listener();
    }
  }

  start(): void {
    this.#client.start();
  }

  stop(): void {
    this.#client.stop();
  }

  // pairWith trades a code from `muxsy web` for a token, then connects.
  async pairWith(code: string): Promise<void> {
    try {
      await this.#client.pairWith(code);
    } catch (error) {
      const problem = error instanceof Refused
        ? "That code was not accepted. Codes work once and expire; run muxsy web for a new one."
        : `Could not reach the daemon: ${error instanceof Error ? error.message : String(error)}`;
      this.#set({ connection: { state: "unpaired", problem } });
    }
  }

  // call answers with a method's result; timeoutMs lengthens the deadline for
  // a method that runs a session's hooks or starts agents.
  async call<T extends z.ZodType>(method: string, params: JsonValue, schema: T, timeoutMs?: number): Promise<z.output<T>> {
    return this.#client.call(method, params, schema, timeoutMs);
  }

  // ticket buys a ticket for a WebSocket of the page's own, such as a terminal.
  async ticket(): Promise<string> {
    return this.#client.ticket();
  }

  // setSetting keeps one of this client's settings, as the picker keeps its
  // own. The daemon runs calls concurrently, so one setting's writes go one at
  // a time, and a write a later one replaced is skipped: the last value wins.
  setSetting(key: string, value: string): Promise<void> {
    this.#set({ settings: { ...this.#snapshot.settings, [key]: value } });
    this.#latest.set(key, value);
    const write = (this.#writes.get(key) ?? Promise.resolve())
      .catch(() => {})
      .then(async () => {
        if (this.#latest.get(key) === value) {
          await this.call(Method.uiSet, { ui: UI, key, value }, z.unknown());
        }
      });
    this.#writes.set(key, write);
    return write;
  }

  #prepare: NonNullable<BrowserClientOptions["prepare"]> = async ({ rpc, hello, signal }) => {
    // Only the bundled page is replaced alongside the daemon.
    if (this.#version !== undefined && hello.version !== this.#version) {
      this.stop();
      this.#reload();
      return;
    }
    const [remembered, config] = await Promise.all([
      rpc.call(Method.uiGet, { ui: UI }, uiSettingsSchema),
      rpc.call(Method.uiConfig, { ui: UI }, uiConfigSchema).catch(() => ({})),
    ]);
    if (!signal.aborted) {
      this.#version = hello.version;
      this.#preparedSettings = configuredPreferences(remembered, config);
    }
  };

  #applyUpdate(update: BrowserUpdate): void {
    switch (update.kind) {
      case "connected":
        this.#set({
          connection: { state: "live" }, list: update.list, self: update.hello.host,
          terminals: update.hello.terminals === true, settings: this.#preparedSettings,
        });
        break;
      case "sessions":
        this.#set({ list: update.list });
        break;
      case "connecting":
        this.#set({ connection: { state: "connecting" } });
        break;
      case "offline":
        this.#set({ connection: { state: "offline", problem: update.problem } });
        break;
      case "unpaired": {
        const problem = update.refused ? "This browser's pairing was revoked or has expired. Run muxsy web for a new code." : undefined;
        this.#set({ connection: { state: "unpaired", problem } });
        break;
      }
    }
  }
}
