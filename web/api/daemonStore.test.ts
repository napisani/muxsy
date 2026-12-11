import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { list, session } from "../model/fixtures.ts";
import { BrowserClient } from "./browserClient.ts";
import { PROTOCOL, type DaemonEvent } from "./contracts.ts";
import { DaemonStore } from "./daemonStore.ts";
import { RpcSocket, type JsonValue } from "./rpc.ts";

type Call = { id: number; method: string; params: Record<string, string | number | undefined> };

// FakeSocket stands for the daemon's end of one WebSocket: it opens at once
// and hands each call to the test's daemon.
class FakeSocket extends EventTarget {
  static OPEN = 1;
  static all: FakeSocket[] = [];
  static answer: (socket: FakeSocket, call: Call) => void = () => {};
  sent: Call[] = [];
  readyState = 0;
  url: string;
  constructor(url: string | URL) {
    super();
    this.url = String(url);
    FakeSocket.all.push(this);
    queueMicrotask(() => {
      if (this.readyState === 0) {
        this.readyState = FakeSocket.OPEN;
        this.dispatchEvent(new Event("open"));
      }
    });
  }
  send(data: string) {
    const call = JSON.parse(data);
    this.sent.push(call);
    FakeSocket.answer(this, call);
  }
  reply(id: number, result: JsonValue) {
    this.dispatchEvent(new MessageEvent("message", { data: JSON.stringify({ jsonrpc: "2.0", id, result }) }));
  }
  notify(event: DaemonEvent) {
    this.dispatchEvent(new MessageEvent("message", { data: JSON.stringify({ jsonrpc: "2.0", method: "events.event", params: event }) }));
  }
  close() {
    if (this.readyState !== 3) {
      this.readyState = 3;
      this.dispatchEvent(Object.assign(new Event("close"), { reason: "closed" }));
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
  localStorage.setItem("muxsy.pairing", JSON.stringify({ id: "p1", token: "secret" }));
  vi.stubGlobal("WebSocket", FakeSocket);
  vi.stubGlobal("fetch", (path: string) => {
    if (path === "/v1/ticket") {
      return ticketStatus === 200 ? json({ ticket: "t" }) : Promise.resolve(new Response("denied", { status: ticketStatus }));
    }
    return json({ protocol: { major: 3, minor: 15 }, host: "mbp", version });
  });
  FakeSocket.answer = (socket, call) => {
    const results = new Map<string, JsonValue>([
      ["events.subscribe", { seq: 4, generation: "g1", list: JSON.parse(JSON.stringify(list({ all: [session("web")] }))) }],
      ["ui.get", { sort: "branch" }],
      ["ui.config", uiConfig],
    ]);
    queueMicrotask(() => socket.reply(call.id, results.get(call.method) ?? null));
  };
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function live(store: DaemonStore) {
  await vi.waitFor(() => expect(store.snapshot().connection.state).toBe("live"));
}

it("delivers out-of-order config replies to the client that requested each one", async () => {
  const socket = new RpcSocket("ticket");
  try {
    FakeSocket.answer = (wire) => {
      if (wire.sent.length === 2) {
        for (const pending of [...wire.sent].reverse()) {
          wire.reply(pending.id, { title: String(pending.params.ui) });
        }
      }
    };
    const answers = await Promise.all([socket.uiConfig("board"), socket.uiConfig("picker")]);
    expect(answers).toEqual([{ title: "board" }, { title: "picker" }]);
  } finally {
    socket.close();
  }
});

describe("DaemonStore", () => {
  it("connects with its pairing, subscribes, and folds the daemon's events in", async () => {
    const store = new DaemonStore();
    store.start();
    await live(store);
    expect(store.snapshot().self).toBe("mbp");
    expect(store.snapshot().settings).toEqual({ sort: "branch" });
    expect(FakeSocket.all[0]?.url).toContain(`protocol=${PROTOCOL}`);
    FakeSocket.all[0]?.notify({ seq: 5, type: "session.added", session: session("api") });
    expect(store.snapshot().list?.all.map((row) => row.name)).toEqual(["web", "api"]);
    store.stop();
  });

  it("reconnects after the connection drops and resumes after the last event it applied", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const store = new DaemonStore();
    store.start();
    await live(store);
    FakeSocket.all[0]?.notify({ seq: 5, type: "session.added", session: session("before-drop") });
    const answer = FakeSocket.answer;
    FakeSocket.answer = (socket, call) => {
      if (call.method === "events.subscribe") {
        socket.reply(call.id, {
          seq: 6, generation: "g1", events: [{ seq: 6, type: "session.added", session: session("during-drop") }],
        });
      } else {
        answer(socket, call);
      }
    };
    FakeSocket.all[0]?.close();
    await vi.waitFor(() => expect(store.snapshot().connection.state).toBe("offline"));
    await vi.advanceTimersByTimeAsync(1000);
    await live(store);
    const resumed = FakeSocket.all[1]?.sent.find((call) => call.method === "events.subscribe");
    expect(resumed?.params).toEqual({ after: 5, generation: "g1" });
    expect(store.snapshot().list?.all.map((row) => row.name)).toEqual(["web", "before-drop", "during-drop"]);
    store.stop();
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
    socket.notify({ seq: 5, type: "session.added", session: session("before-drop") });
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
    const resumed = FakeSocket.all[1]?.sent.find((call) => call.method === "events.subscribe");
    expect(resumed?.params).toEqual({ after: 5, generation: "g1" });
    socket.notify({ seq: 99, type: "session.added", session: session("late-from-old-socket") });
    expect(store.snapshot().list?.all.map((row) => row.name)).not.toContain("late-from-old-socket");
    const replacement = FakeSocket.all[1];
    store.stop();
    const callsAtStop = replacement?.sent.length;
    await vi.advanceTimersByTimeAsync(60_000);
    expect(replacement?.sent).toHaveLength(callsAtStop ?? 0);
    expect(FakeSocket.all).toHaveLength(2);
  });

  it("uses valid Lua preferences instead of remembered values and fetches them again on reconnect", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    uiConfig = { sort: "pr-number", inbox_view: "terminal", view: false, custom_field: 10 };
    const store = new DaemonStore();
    store.start();
    await live(store);
    expect(store.snapshot().settings).toEqual({ sort: "pr-number", inbox_view: "terminal" });
    uiConfig = { inbox_view: "text" };
    FakeSocket.all[0]?.close();
    await vi.advanceTimersByTimeAsync(1000);
    await live(store);
    expect(store.snapshot().settings).toEqual({ sort: "branch", inbox_view: "text" });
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

  it("forgets a pairing the daemon refuses and asks to pair again", async () => {
    ticketStatus = 401;
    const store = new DaemonStore();
    store.start();
    await vi.waitFor(() => expect(store.snapshot().connection.state).toBe("unpaired"));
    expect(localStorage.getItem("muxsy.pairing")).toBeNull();
  });

  it("writes one setting at a time and ends on the last value", async () => {
    const store = new DaemonStore();
    store.start();
    await live(store);
    const socket = FakeSocket.all[0];
    const held: Call[] = [];
    FakeSocket.answer = (_socket, call) => held.push(call);
    const first = store.setSetting("sort", "a");
    await vi.waitFor(() => expect(held).toHaveLength(1));
    // b and c arrive while a is still being written: b is never sent.
    const later = [store.setSetting("sort", "b"), store.setSetting("sort", "c")];
    socket?.reply(held[0]?.id ?? 0, null);
    await vi.waitFor(() => expect(held).toHaveLength(2));
    socket?.reply(held[1]?.id ?? 0, null);
    await Promise.all([first, ...later]);
    expect(held.map((call) => call.params.value)).toEqual(["a", "c"]);
    expect(store.snapshot().settings.sort).toBe("c");
    store.stop();
  });

  it("doesn't open a socket or retry when stopped while its ticket is in flight", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const ticket = Promise.withResolvers<Response>();
    const fetch = vi.fn(() => ticket.promise);
    vi.stubGlobal("fetch", fetch);
    const store = new DaemonStore();
    store.start();
    store.start();
    store.stop();
    ticket.resolve(new Response(JSON.stringify({ ticket: "t" })));
    await vi.advanceTimersByTimeAsync(60_000);
    expect(fetch).toHaveBeenCalledOnce();
    expect(FakeSocket.all).toHaveLength(0);
    expect(localStorage.getItem("muxsy.pairing")).not.toBeNull();
  });

  it("gives up on a connection the network drops without saying so, and tries again", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    vi.stubGlobal("fetch", (_path: string, init: RequestInit) =>
      new Promise((_resolve, reject) => init.signal?.addEventListener("abort", () => reject(init.signal?.reason))));
    const store = new DaemonStore();
    store.start();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(store.snapshot().connection).toMatchObject({ state: "offline" });
    store.stop();
  });
});

describe("BrowserClient pairing", () => {
  it("does not save or connect a pairing that finishes after stop", async () => {
    const response = Promise.withResolvers<Response>();
    const fetchPair = vi.fn((_path: string, _init: RequestInit) => response.promise);
    vi.stubGlobal("fetch", fetchPair);
    const update = vi.fn();
    const client = new BrowserClient({ storageKey: "muxsy.pairing", update });
    const stored = localStorage.getItem("muxsy.pairing");

    const pairing = client.pairWith("first-code");
    client.stop();
    response.resolve(new Response(JSON.stringify({ id: "late", token: "late-token" })));
    await pairing;

    expect(fetchPair.mock.calls[0]?.[1].signal?.aborted).toBe(true);
    expect(localStorage.getItem("muxsy.pairing")).toBe(stored);
    expect(update).not.toHaveBeenCalled();
    expect(fetchPair).toHaveBeenCalledOnce();
  });

  it("uses the latest pairing when the earlier reply arrives last", async () => {
    const older = Promise.withResolvers<Response>();
    const newer = Promise.withResolvers<Response>();
    const exchange = vi.fn().mockReturnValueOnce(older.promise).mockReturnValueOnce(newer.promise);
    const daemonFetch = globalThis.fetch;
    const fetchCalls = vi.fn((path: string, init: RequestInit) =>
      path === "/v1/pair" ? exchange(init) : daemonFetch(path, init));
    vi.stubGlobal("fetch", fetchCalls);
    const client = new BrowserClient({ storageKey: "muxsy.pairing", update: vi.fn() });

    const first = client.pairWith("first-code");
    const second = client.pairWith("second-code");
    newer.resolve(new Response(JSON.stringify({ id: "newer", token: "newer-token" })));
    await second;
    older.resolve(new Response(JSON.stringify({ id: "older", token: "older-token" })));
    await first;

    expect(localStorage.getItem("muxsy.pairing")).toBe(JSON.stringify({ id: "newer", token: "newer-token" }));
    const tickets = fetchCalls.mock.calls.filter(([path]) => path === "/v1/ticket");
    expect(tickets).toHaveLength(1);
    expect(new Headers(tickets[0]?.[1].headers).get("Authorization")).toBe("Bearer newer-token");
    client.stop();
  });
});
