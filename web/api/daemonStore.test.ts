import { Deferred, Effect, Fiber, Schema, type StandardSchema } from "effect";
import { beforeEach, describe, expect, it, vi } from "bun:test";
import { list, session } from "../model/fixtures.ts";
import { handshake, seal, unseal } from "./transport/noise.ts";
import { BrowserClient } from "./browserClient.ts";
import { PROTOCOL, type DaemonEvent } from "./contracts.ts";
import { DaemonStore } from "./daemonStore.ts";
import { RpcSocket, type JsonValue } from "./rpc.ts";

type Call = {
  id: number;
  method: string;
  params: Record<string, string | number | undefined>;
};

// FakeSocket stands for the daemon's end of one WebSocket: it opens at once
// and hands each call to the test's daemon.
class FakeSocket extends EventTarget {
  static OPEN = 1;
  static all: FakeSocket[] = [];
  static answer: (socket: FakeSocket, call: Call) => void = () => {};
  static exchanges: FakeSocket[] = [];
  static admit: (
    socket: FakeSocket,
    request: { op: string; code?: string; token?: string },
  ) => void;
  state?: ReturnType<ReturnType<typeof handshake>["finalize"]>;
  admitted = false;
  sent: Call[] = [];
  readyState = 0;
  url: string;
  constructor(url: string | URL) {
    super();
    this.url = String(url);
    queueMicrotask(() => {
      if (this.readyState === 0) {
        this.readyState = FakeSocket.OPEN;
        this.dispatchEvent(new Event("open"));
      }
    });
  }
  send(data: Uint8Array) {
    if (!this.state) {
      const responder = handshake(false);
      responder.readMessage(data, new Uint8Array());
      const response = new Uint8Array(48);
      responder.writeMessage(new Uint8Array(), response);
      this.state = responder.finalize();
      this.dispatchEvent(new MessageEvent("message", { data: response }));

      return;
    }

    const call = JSON.parse(String(unseal(this.state, data)));

    if (!this.admitted) {
      this.admitted = true;

      if (call.op === "rpc") {
        FakeSocket.all.push(this);
        this.respond({ status: 200 });
      } else {
        FakeSocket.exchanges.push(this);
        FakeSocket.admit(this, call);
      }

      return;
    }

    this.sent.push(call);
    FakeSocket.answer(this, call);
  }
  respond(
    value: JsonValue | { jsonrpc: string; method: string; params: DaemonEvent },
  ) {
    if (this.state) {
      const data = seal(this.state, JSON.stringify(value));
      this.dispatchEvent(new MessageEvent("message", { data }));
    }
  }
  reply(id: number, result: JsonValue) {
    this.respond({ jsonrpc: "2.0", id, result });
  }
  notify(event: DaemonEvent) {
    this.respond({ jsonrpc: "2.0", method: "events.event", params: event });
  }
  close() {
    if (this.readyState !== 3) {
      this.readyState = 3;
      this.dispatchEvent(
        Object.assign(new Event("close"), { reason: "closed" }),
      );
    }
  }
}

function json(body: JsonValue) {
  return Promise.resolve(new Response(JSON.stringify(body)));
}

let ticketStatus = 200;
let version = "v1";
let uiConfig: JsonValue;

beforeEach(() => {
  FakeSocket.all = [];
  ticketStatus = 200;
  version = "v1";
  uiConfig = {};
  localStorage.setItem(
    "muxsy.pairing",
    JSON.stringify({ id: "p1", token: "secret" }),
  );
  vi.stubGlobal("WebSocket", FakeSocket);
  FakeSocket.exchanges = [];
  FakeSocket.admit = (socket) =>
    socket.respond({ status: ticketStatus, ticket: "t" });
  vi.stubGlobal("fetch", () =>
    json({ protocol: { major: 4, minor: 0 }, host: "mbp", version }),
  );
  FakeSocket.answer = (socket, call) => {
    const results = new Map<string, JsonValue>([
      [
        "events.subscribe",
        {
          seq: 4,
          generation: "g1",
          list: JSON.parse(JSON.stringify(list({ all: [session("web")] }))),
        },
      ],
      ["ui.get", { sort: "branch" }],
      ["ui.config", uiConfig],
    ]);

    queueMicrotask(() =>
      socket.reply(call.id, results.get(call.method) ?? null),
    );
  };
});

async function live(store: DaemonStore) {
  await vi.waitFor(() =>
    expect(store.snapshot().connection.state).toBe("live"),
  );
}

it("delivers out-of-order config replies to the client that requested each one", async () => {
  await Effect.runPromise(
    Effect.scoped(
      Effect.gen(function* () {
        const socket = yield* RpcSocket.open("ticket");
        FakeSocket.answer = (wire) => {
          if (wire.sent.length === 2) {
            for (const pending of [...wire.sent].reverse()) {
              wire.reply(pending.id, { title: String(pending.params.ui) });
            }
          }
        };

        const answers = yield* Effect.forEach(
          ["board", "picker"],
          (ui) => socket.callEffect("ui.config", { ui }, Schema.JsonObject),
          { concurrency: 2 },
        );

        expect(answers).toEqual([{ title: "board" }, { title: "picker" }]);
      }),
    ),
  );
});

it("accepts a consumer's Standard Schema decoder on both Promise RPC entry points", async () => {
  const standard: StandardSchema.StandardSchemaV1<unknown, string> = {
    "~standard": {
      version: 1,
      vendor: "fixture",
      validate(input) {
        return this.vendor === "fixture" && Schema.is(Schema.String)(input)
          ? { value: input.toUpperCase() }
          : { issues: [{ message: "expected text" }] };
      },
    },
  };

  const answer = FakeSocket.answer;
  const update = vi.fn();

  const client = new BrowserClient({
    storageKey: "muxsy.pairing",
    update,
    prepare: async ({ rpc }) => {
      expect(await rpc.call("fixture.valid", {}, standard)).toBe("TITLE");
    },
  });

  FakeSocket.answer = (socket, call) => {
    if (call.method.startsWith("fixture.")) {
      socket.reply(call.id, call.method === "fixture.valid" ? "title" : 17);
    } else {
      answer(socket, call);
    }
  };

  client.start();
  await vi.waitFor(() =>
    expect(update).toHaveBeenCalledWith(
      expect.objectContaining({ kind: "connected" }),
    ),
  );
  await expect(client.call("fixture.valid", {}, standard)).resolves.toBe(
    "TITLE",
  );
  await expect(
    client.call("fixture.invalid", {}, standard),
  ).rejects.toMatchObject({
    message: expect.stringContaining("shape this page does not read"),
  });
  await Effect.runPromise(client.dispose());
});

it("allows an interrupted caller to leave without closing or replaying the socket", async () => {
  await Effect.runPromise(
    Effect.scoped(
      Effect.gen(function* () {
        const rpc = yield* RpcSocket.open("ticket");
        const sent = yield* Deferred.make<number>();

        FakeSocket.answer = (wire, call) => {
          if (call.method === "old") {
            Deferred.doneUnsafe(sent, Effect.succeed(call.id));
          } else {
            wire.reply(call.id, "fresh");
          }
        };

        const old = yield* rpc
          .callEffect("old", {}, Schema.String, 50)
          .pipe(Effect.forkChild);

        const id = yield* Deferred.await(sent);

        yield* Fiber.interrupt(old);
        const wire = FakeSocket.all[0];

        wire?.reply(id, "stale");
        expect(yield* rpc.callEffect("new", {}, Schema.String)).toBe("fresh");
        expect(wire?.sent.map(({ method }) => method)).toEqual(["old", "new"]);
        expect(wire?.readyState).toBe(FakeSocket.OPEN);
      }),
    ),
  );
  expect(FakeSocket.all[0]?.readyState).toBe(3);
});

describe("DaemonStore", () => {
  it("applies a notification delivered in the same batch as the subscription reply", async () => {
    const store = new DaemonStore();
    const answer = FakeSocket.answer;

    FakeSocket.answer = (socket, call) => {
      if (call.method === "events.subscribe") {
        socket.reply(call.id, {
          seq: 4,
          generation: "g1",
          list: list({ all: [session("web")] }),
        });
        socket.notify({
          seq: 5,
          type: "session.added",
          session: session("in-batch"),
        });
      } else {
        answer(socket, call);
      }
    };

    store.start();
    await vi.waitFor(() =>
      expect(store.snapshot().list?.all.map((row) => row.name)).toEqual([
        "web",
        "in-batch",
      ]),
    );
    await Effect.runPromise(store.dispose());
  });
  it("connects with its pairing, subscribes, and folds the daemon's events in", async () => {
    const store = new DaemonStore();
    store.start();
    await live(store);
    expect(store.snapshot().self).toBe("mbp");
    expect(store.snapshot().settings).toEqual({ sort: "branch" });
    expect(FakeSocket.all[0]?.url).toContain(`protocol=${PROTOCOL}`);
    FakeSocket.all[0]?.notify({
      seq: 5,
      type: "session.added",
      session: session("api"),
    });
    await vi.waitFor(() =>
      expect(store.snapshot().list?.all.map((row) => row.name)).toEqual([
        "web",
        "api",
      ]),
    );
    store.stop();
  });

  it("reconnects after the connection drops and resumes after the last event it applied", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const store = new DaemonStore();
    store.start();
    await live(store);
    FakeSocket.all[0]?.notify({
      seq: 5,
      type: "session.added",
      session: session("before-drop"),
    });
    const answer = FakeSocket.answer;
    FakeSocket.answer = (socket, call) => {
      if (call.method === "events.subscribe") {
        socket.reply(call.id, {
          seq: 6,
          generation: "g1",
          events: [
            { seq: 6, type: "session.added", session: session("during-drop") },
          ],
        });
      } else {
        answer(socket, call);
      }
    };

    FakeSocket.all[0]?.close();
    await vi.waitFor(() =>
      expect(store.snapshot().connection.state).toBe("offline"),
    );
    await vi.advanceTimersByTimeAsync(1000);
    await live(store);

    const resumed = FakeSocket.all[1]?.sent.find(
      (call) => call.method === "events.subscribe",
    );

    expect(resumed?.params).toEqual({ after: 5, generation: "g1" });
    expect(store.snapshot().list?.all.map((row) => row.name)).toEqual([
      "web",
      "before-drop",
      "during-drop",
    ]);
    store.stop();
  });

  it("keeps the last good cursor across a live gap and starts fresh after a gapped replay", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const store = new DaemonStore();

    try {
      store.start();
      await live(store);
      const answer = FakeSocket.answer;

      FakeSocket.answer = (socket, call) => {
        if (
          call.method === "events.subscribe" &&
          call.params.after !== undefined
        ) {
          socket.reply(call.id, {
            seq: 6,
            generation: "g1",
            events: [
              { seq: 6, type: "session.added", session: session("incomplete") },
            ],
          });
        } else if (call.method === "events.subscribe") {
          socket.reply(call.id, {
            seq: 6,
            generation: "g1",
            list: list({ all: [session("fresh")] }),
          });
        } else {
          answer(socket, call);
        }
      };

      FakeSocket.all[0]?.notify({
        seq: 6,
        type: "session.added",
        session: session("gap"),
      });
      await vi.waitFor(() =>
        expect(store.snapshot().connection.state).toBe("offline"),
      );
      expect(store.snapshot().list?.all.map((row) => row.name)).toEqual([
        "web",
      ]);
      await vi.advanceTimersByTimeAsync(1000);
      await vi.waitFor(() =>
        expect(
          FakeSocket.all[1]?.sent.find(
            (call) => call.method === "events.subscribe",
          )?.params,
        ).toEqual({ after: 4, generation: "g1" }),
      );
      await vi.waitFor(() =>
        expect(store.snapshot().connection).toMatchObject({
          state: "offline",
          problem: expect.stringContaining("complete session list"),
        }),
      );
      expect(store.snapshot().list?.all.map((row) => row.name)).toEqual([
        "web",
      ]);
      await vi.advanceTimersByTimeAsync(2000);
      await live(store);
      expect(
        FakeSocket.all[2]?.sent.find(
          (call) => call.method === "events.subscribe",
        )?.params,
      ).toEqual({});
      expect(store.snapshot().list?.all.map((row) => row.name)).toEqual([
        "fresh",
      ]);
    } finally {
      await Effect.runPromise(store.dispose());
    }
  });

  it("reconnects and resumes when an idle socket stops answering without closing", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const store = new DaemonStore();
    store.start();
    await live(store);
    const [socket] = FakeSocket.all;

    if (!socket) {
      throw new Error("expected a live socket");
    }

    socket.notify({
      seq: 5,
      type: "session.added",
      session: session("before-drop"),
    });
    const beforeProbe = socket.sent.length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(socket.sent).toHaveLength(beforeProbe + 1);
    expect(store.snapshot().connection.state).toBe("live");
    const answer = FakeSocket.answer;
    FakeSocket.answer = (connection, call) => {
      if (connection !== socket) {
        answer(connection, call);
      }
    };

    const close = vi.spyOn(socket, "close").mockImplementation(() => {});

    await vi.advanceTimersByTimeAsync(35_000);
    expect(store.snapshot().connection.state).toBe("offline");
    expect(close).toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1000);
    await live(store);

    const resumed = FakeSocket.all[1]?.sent.find(
      (call) => call.method === "events.subscribe",
    );

    expect(resumed?.params).toEqual({ after: 5, generation: "g1" });
    socket.notify({
      seq: 99,
      type: "session.added",
      session: session("late-from-old-socket"),
    });
    expect(store.snapshot().list?.all.map((row) => row.name)).not.toContain(
      "late-from-old-socket",
    );
    const replacement = FakeSocket.all[1];
    store.stop();
    const callsAtStop = replacement?.sent.length;
    await vi.advanceTimersByTimeAsync(60_000);
    expect(replacement?.sent).toHaveLength(callsAtStop ?? 0);
    expect(FakeSocket.all).toHaveLength(2);
  });

  it("uses valid Lua preferences instead of remembered values and fetches them again on reconnect", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    uiConfig = {
      sort: "pr-number",
      inbox_view: "terminal",
      view: false,
      custom_field: 10,
    };
    const store = new DaemonStore();
    store.start();
    await live(store);
    expect(store.snapshot().settings).toEqual({
      sort: "pr-number",
      inbox_view: "terminal",
    });
    uiConfig = { inbox_view: "text" };
    FakeSocket.all[0]?.close();
    await vi.advanceTimersByTimeAsync(1000);
    await live(store);
    expect(store.snapshot().settings).toEqual({
      sort: "branch",
      inbox_view: "text",
    });
    store.stop();
  });

  it("reloads the page when it reconnects to a daemon of another version", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const reload = vi.fn();
    const store = new DaemonStore(reload);
    store.start();
    await live(store);
    FakeSocket.all[0]?.close();
    await vi.advanceTimersByTimeAsync(1000);
    await live(store);
    expect(reload).not.toHaveBeenCalled();
    FakeSocket.all[1]?.close();
    version = "v2";
    await vi.advanceTimersByTimeAsync(2000);
    await vi.waitFor(() => expect(reload).toHaveBeenCalledOnce());
    store.stop();
  });

  it("keeps RPC live through an upgrade until the feedback editor closes", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const reload = vi.fn();
    const store = new DaemonStore(reload);
    store.start();
    await live(store);
    const release = store.deferReload();

    FakeSocket.all[0]?.close();
    version = "v2";
    await vi.advanceTimersByTimeAsync(2000);
    await live(store);
    expect(FakeSocket.all).toHaveLength(2);
    expect(reload).not.toHaveBeenCalled();
    await Effect.runPromise(store.call("ui.feedback", {}, Schema.Unknown));
    expect(FakeSocket.all[1]?.sent.at(-1)?.method).toBe("ui.feedback");
    release();
    expect(reload).toHaveBeenCalledOnce();
    store.stop();
  });

  it("keeps a pairing and retries when the ticket store fails", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    ticketStatus = 500;
    const store = new DaemonStore();
    store.start();
    await vi.waitFor(() =>
      expect(store.snapshot().connection.state).toBe("offline"),
    );
    expect(localStorage.getItem("muxsy.pairing")).not.toBeNull();
    ticketStatus = 200;
    await vi.advanceTimersByTimeAsync(1000);
    await live(store);
    store.stop();
  });

  it("forgets a pairing the daemon refuses and asks to pair again", async () => {
    ticketStatus = 401;
    const store = new DaemonStore();
    store.start();
    await vi.waitFor(() =>
      expect(store.snapshot().connection.state).toBe("unpaired"),
    );
    expect(localStorage.getItem("muxsy.pairing")).toBeNull();
  });

  it("writes one setting at a time and ends on the last value", async () => {
    const store = new DaemonStore();
    store.start();
    await live(store);
    const socket = FakeSocket.all[0];
    const held: Call[] = [];
    FakeSocket.answer = (wire, call) => {
      held.push(call);

      if (call.params.value !== "a") {
        queueMicrotask(() => wire.reply(call.id, null));
      }
    };

    const first = Effect.runPromise(store.setSetting("sort", "a"));

    await vi.waitFor(() => expect(held).toHaveLength(1));

    const later = ["c", "b", "c"].map((value) =>
      Effect.runPromise(store.setSetting("sort", value)),
    );

    await Effect.runPromise(store.setSetting("view", "wide"));
    expect(held.map((call) => call.params.value)).toEqual(["a", "wide"]);
    socket?.reply(held[0]?.id ?? 0, null);
    await Promise.all([first, ...later]);
    expect(held.map((call) => call.params.value)).toEqual(["a", "wide", "c"]);
    expect(store.snapshot().settings).toMatchObject({
      sort: "c",
      view: "wide",
    });
    store.stop();
  });

  it("persists the queued preference even after the view stops waiting", async () => {
    const store = new DaemonStore();

    store.start();
    await live(store);
    const socket = FakeSocket.all[0];
    const held: Call[] = [];

    FakeSocket.answer = (_socket, call) => held.push(call);
    const first = Effect.runPromise(store.setSetting("sort", "a"));

    await vi.waitFor(() => expect(held).toHaveLength(1));
    const view = Effect.runFork(store.setSetting("sort", "b"));

    expect(store.snapshot().settings.sort).toBe("b");
    await Effect.runPromise(Fiber.interrupt(view));
    socket?.reply(held[0]?.id ?? 0, null);
    await first;
    await vi.waitFor(() =>
      expect(held.map(({ params }) => params.value)).toEqual(["a", "b"]),
    );
    socket?.reply(held[1]?.id ?? 0, null);
    await Effect.runPromise(store.dispose());
  });

  it("doesn't open RPC or retry when stopped while its ticket is in flight", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    FakeSocket.admit = () => {};

    const store = new DaemonStore();
    store.start();
    store.start();
    await vi.waitFor(() => expect(FakeSocket.exchanges).toHaveLength(1));
    store.stop();
    FakeSocket.exchanges[0]?.respond({ status: 200, ticket: "t" });
    await vi.advanceTimersByTimeAsync(60_000);
    expect(FakeSocket.exchanges).toHaveLength(1);
    expect(FakeSocket.exchanges[0]?.readyState).toBe(3);
    expect(FakeSocket.all).toHaveLength(0);
    expect(localStorage.getItem("muxsy.pairing")).not.toBeNull();
  });

  it("closes the encrypted socket when a ticket exchange times out", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    FakeSocket.admit = () => {};

    const store = new DaemonStore();
    store.start();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(FakeSocket.exchanges[0]?.readyState).toBe(3);
    expect(store.snapshot().connection).toEqual({
      state: "offline",
      problem: "ticket got no answer in time",
    });
    expect(FakeSocket.all).toHaveLength(0);
    await Effect.runPromise(store.dispose());
  });

  it("gives up on a connection the network drops without saying so, and tries again", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    vi.stubGlobal(
      "fetch",
      (_path: string, init: RequestInit) =>
        new Promise((_resolve, reject) =>
          init.signal?.addEventListener("abort", () =>
            reject(init.signal?.reason),
          ),
        ),
    );
    const store = new DaemonStore();
    store.start();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(store.snapshot().connection).toMatchObject({ state: "offline" });
    store.stop();
  });
});

describe("BrowserClient pairing", () => {
  it("does not save or connect a pairing that finishes after stop", async () => {
    FakeSocket.admit = () => {};

    const update = vi.fn();
    const client = new BrowserClient({ storageKey: "muxsy.pairing", update });
    const stored = localStorage.getItem("muxsy.pairing");
    const pairing = client.pairWith("first-code");
    await vi.waitFor(() => expect(FakeSocket.exchanges).toHaveLength(1));
    client.stop();
    FakeSocket.exchanges[0]?.respond({
      status: 200,
      id: "late",
      token: "late-token",
    });
    await pairing;
    expect(FakeSocket.exchanges[0]?.readyState).toBe(3);
    expect(localStorage.getItem("muxsy.pairing")).toBe(stored);
    expect(update).not.toHaveBeenCalled();
  });

  it("uses the latest pairing when the earlier reply arrives last", async () => {
    const tickets: string[] = [];
    FakeSocket.admit = (socket, request) => {
      if (request.token) {
        tickets.push(request.token);
        socket.respond({ status: 200, ticket: "t" });
      }
    };

    const client = new BrowserClient({
      storageKey: "muxsy.pairing",
      update: vi.fn(),
    });

    const first = client.pairWith("first-code");
    await vi.waitFor(() => expect(FakeSocket.exchanges).toHaveLength(1));
    const second = client.pairWith("second-code");
    await vi.waitFor(() => expect(FakeSocket.exchanges).toHaveLength(2));
    FakeSocket.exchanges[1]?.respond({
      status: 200,
      id: "newer",
      token: "newer-token",
    });
    await second;
    FakeSocket.exchanges[0]?.respond({
      status: 200,
      id: "older",
      token: "older-token",
    });
    await first;
    expect(localStorage.getItem("muxsy.pairing")).toBe(
      JSON.stringify({ id: "newer", token: "newer-token" }),
    );
    await vi.waitFor(() => expect(tickets).toEqual(["newer-token"]));
    client.stop();
  });
});
