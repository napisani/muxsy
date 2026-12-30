import { Effect, Exit, Fiber, Schema, Scope, Semaphore } from "effect";
import { AtomRef } from "effect/reactivity";
import {
  BrowserClient,
  PageReplaced,
  type BrowserUpdate,
} from "./browserClient.ts";
import {
  Event,
  Method,
  uiSettingsSchema,
  type SessionList,
} from "./contracts.ts";
import { configuredPreferences, uiConfigSchema } from "../model/preferences.ts";
import type { CallProblem, JsonValue } from "./rpc.ts";
import { SettingWrites } from "./setting-writes.ts";

export const UI = "web";

export type Connection =
  | { state: "unpaired"; problem?: string }
  | { state: "connecting" }
  | { state: "live" }
  | { state: "offline"; problem: string };

export type DaemonSnapshot = {
  connection: Connection;
  /** The last list is kept during an outage. */
  list?: SessionList;
  self?: string;
  version?: string;
  terminals?: boolean;
  devFeedback?: boolean;
  /** Revision of the automation list, independent of the session mirror. */
  automations: number;
  pluginSignals?: Readonly<Record<string, { name: string; seq: number }>>;
  settings: Readonly<Record<string, string>>;
};

export class DaemonStore {
  #snapshot = AtomRef.make<DaemonSnapshot>({
    connection: { state: "connecting" },
    settings: {},
    automations: 0,
  });
  #client: BrowserClient;
  #preparedSettings: Readonly<Record<string, string>> = {};
  #version?: string;
  #holdReload = false;
  #pendingReload?: () => void;
  #writes = new SettingWrites<symbol, Semaphore.Semaphore>();
  #writeScope = Scope.makeUnsafe();
  readonly snapshotRef: AtomRef.ReadonlyRef<DaemonSnapshot> = this.#snapshot;

  constructor(reload: () => void = () => location.reload()) {
    this.#client = new BrowserClient(
      {
        storageKey: "muxsy.pairing",
        update: (update) => this.#applyUpdate(update),
        onEvent: (event) => {
          if (
            event.type === Event.pluginSignal &&
            event.plugin &&
            event.signal
          ) {
            this.#set({
              pluginSignals: {
                ...this.snapshot().pluginSignals,
                [event.plugin]: { name: event.signal, seq: event.seq },
              },
            });
          }

          if (event.type === Event.automationChanged) {
            this.#set({ automations: this.snapshot().automations + 1 });
          }
        },
      },
      ({ rpc, hello }) =>
        Effect.gen({ self: this }, function* () {
          if (this.#version !== undefined && hello.version !== this.#version) {
            if (!this.#holdReload) {
              reload();

              return yield* new PageReplaced();
            }

            this.#pendingReload = reload;
          }

          const [remembered, config] = yield* Effect.all(
            [
              rpc.callEffect(Method.uiGet, { ui: UI }, uiSettingsSchema),
              rpc
                .callEffect(Method.uiConfig, { ui: UI }, uiConfigSchema)
                .pipe(Effect.orElseSucceed(() => ({}))),
            ],
            { concurrency: 2 },
          );

          this.#version = hello.version;
          this.#preparedSettings = configuredPreferences(remembered, config);
        }),
    );
  }

  /** Keep the connection usable for saving the open report, then apply any upgrade. */
  deferReload(): () => void {
    this.#holdReload = true;

    return () => {
      this.#holdReload = false;
      const reload = this.#pendingReload;

      this.#pendingReload = undefined;
      reload?.();
    };
  }

  snapshot = (): DaemonSnapshot => this.snapshotRef.value;

  #set(change: Partial<DaemonSnapshot>): void {
    this.#snapshot.update((snapshot) => ({ ...snapshot, ...change }));
  }

  #unpaired(problem?: string): void {
    this.#snapshot.set({
      connection: { state: "unpaired", problem },
      settings: {},
      automations: 0,
    });
  }

  start(): void {
    this.#client.start();
  }

  stop(): void {
    this.#client.stop();
  }

  dispose() {
    return Scope.close(this.#writeScope, Exit.void).pipe(
      Effect.ensuring(this.#client.dispose()),
    );
  }

  pairWith = (code: string) =>
    this.#client.pairEffect(code).pipe(
      Effect.catchTags({
        Refused: () =>
          Effect.sync(() =>
            this.#unpaired(
              "That code was not accepted. Codes work once and expire; run muxsy web for a new one.",
            ),
          ),
        HttpProblem: ({ message }) =>
          Effect.sync(() =>
            this.#unpaired(`Could not reach the daemon: ${message}`),
          ),
      }),
    );

  call<T>(
    method: string,
    params: JsonValue,
    schema: Schema.ConstraintDecoder<T>,
    timeoutMs?: number,
  ): Effect.Effect<T, CallProblem> {
    return this.#client.callEffect(method, params, schema, timeoutMs);
  }

  ticket = () => this.#client.ticketEffect();

  /** Once the current write finishes, only the latest queued value is sent. */
  setSetting = (key: string, value: string) =>
    Effect.gen({ self: this }, function* () {
      const request = Symbol("queued setting write");

      const gate = this.#writes.reserve(key, request, () =>
        Semaphore.makeUnsafe(1),
      );

      this.#set({ settings: { ...this.snapshot().settings, [key]: value } });

      const write = gate.withPermit(
        Effect.suspend(() =>
          this.#writes.isLatest(key, request)
            ? this.call(
                Method.uiSet,
                { ui: UI, key, value },
                Schema.Unknown,
              ).pipe(Effect.asVoid)
            : Effect.void,
        ),
      );

      // Navigation can stop waiting, but the remembered preference belongs to the app.
      const task = yield* Effect.forkIn(write, this.#writeScope, {
        startImmediately: true,
      });

      yield* Fiber.join(task);
    });

  #applyUpdate(update: BrowserUpdate): void {
    switch (update.kind) {
      case "connected":
        this.#set({
          connection: { state: "live" },
          list: update.list,
          self: update.hello.host,
          version: update.hello.version,
          devFeedback: update.hello.dev_feedback === true,
          terminals: update.hello.terminals === true,
          settings: this.#preparedSettings,
        });
        break;
      case "sessions":
        this.#set({ list: update.list });
        break;
      case "connecting":
        this.#set({ connection: { state: "connecting" } });
        break;
      case "offline":
        this.#set({
          connection: { state: "offline", problem: update.problem },
        });
        break;
      case "unpaired": {
        const problem = update.refused
          ? "This browser's pairing was revoked or has expired. Run muxsy web for a new code."
          : undefined;

        this.#unpaired(problem);
        break;
      }
    }
  }
}
