// One JSON-RPC 2.0 WebSocket to the daemon: calls by id, and the event
// notifications a subscription sends unasked.
import { z } from "zod";
import { Method, PROTOCOL, RpcError, eventSchema, type DaemonEvent } from "./contracts.ts";

// JsonValue is what a call's params may hold.
export type JsonValue = string | number | boolean | null | JsonValue[] | { [key: string]: JsonValue | undefined };

// Every message the daemon sends: a response to a call, or a notification.
const messageSchema = z.object({
  id: z.number().nullish(),
  method: z.string().optional(),
  params: z.unknown().optional(),
  result: z.unknown().optional(),
  error: z.object({ code: z.number(), message: z.string() }).optional(),
});

type Message = z.output<typeof messageSchema>;
const uiConfigSchema = z.record(z.string(), z.json());

// A socket that has not opened by then, or a call not answered by then, means
// a network that drops packets without saying so; closing the socket lets the
// store reconnect instead of waiting forever.
export const OPEN_TIMEOUT_MS = 10_000;
export const CALL_TIMEOUT_MS = 20_000;

export class RpcSocket {
  #socket: WebSocket;
  #next = 1;
  #pending = new Map<number, { settle: (message: Message) => void; fail: (problem: Error) => void }>();
  #opened: Promise<void>;
  #closed: Promise<string>;
  onEvent: (event: DaemonEvent) => void = () => {};

  constructor(ticket: string) {
    const url = new URL("/v1/rpc", location.href);
    url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
    url.searchParams.set("ticket", ticket);
    url.searchParams.set("protocol", PROTOCOL);
    this.#socket = new WebSocket(url);
    this.#opened = new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        reject(new Error("the daemon did not answer in time"));
        this.close();
      }, OPEN_TIMEOUT_MS);
      this.#socket.addEventListener("open", () => {
        clearTimeout(timer);
        resolve();
      }, { once: true });
      this.#socket.addEventListener("error", () => {
        clearTimeout(timer);
        reject(new Error("could not reach the daemon"));
      }, { once: true });
      this.#socket.addEventListener("close", () => {
        clearTimeout(timer);
        reject(new Error("the connection to the daemon closed"));
      }, { once: true });
    });
    this.#socket.addEventListener("message", (message) => this.#receive(String(message.data)));
    this.#closed = new Promise((resolve) => {
      this.#socket.addEventListener("close", (closed) => {
        const reason = closed.reason || "the connection to the daemon closed";
        for (const pending of this.#pending.values()) {
          pending.fail(new Error(reason));
        }
        this.#pending.clear();
        resolve(reason);
      }, { once: true });
    });
  }

  opened(): Promise<void> {
    return this.#opened;
  }

  closed(): Promise<string> {
    return this.#closed;
  }

  close(): void {
    this.#socket.close();
  }

  /** Reads a client's opaque Lua block without interpreting its fields. */
  uiConfig(ui: string): Promise<z.output<typeof uiConfigSchema>> {
    return this.call(Method.uiConfig, { ui }, uiConfigSchema);
  }

  // call answers with the method's result; with no answer within timeoutMs it
  // closes the socket, since the daemon answers every call it receives.
  async call<T extends z.ZodType>(method: string, params: JsonValue, schema: T, timeoutMs = CALL_TIMEOUT_MS): Promise<z.output<T>> {
    await this.#opened;
    if (this.#socket.readyState !== WebSocket.OPEN) {
      throw new Error("the connection to the daemon is not open");
    }
    const id = this.#next++;
    const request = JSON.stringify({ jsonrpc: "2.0", id, method, params });
    return new Promise<z.output<T>>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.#pending.delete(id);
        reject(new Error(`${method} got no answer in time`));
        this.close();
      }, timeoutMs);
      this.#pending.set(id, {
        settle: (message) => {
          clearTimeout(timer);
          if (message.error) {
            reject(new RpcError(message.error.code, message.error.message));
            return;
          }
          const parsed = schema.safeParse(message.result ?? null);
          if (parsed.success) {
            resolve(parsed.data);
          } else {
            reject(new Error(`${method} answered in a shape this page does not read: ${parsed.error.message}`));
          }
        },
        fail: (problem) => {
          clearTimeout(timer);
          reject(problem);
        },
      });
      try {
        this.#socket.send(request);
      } catch (problem) {
        clearTimeout(timer);
        this.#pending.delete(id);
        reject(problem);
      }
    });
  }

  #receive(data: string): void {
    let parsed;
    try {
      parsed = messageSchema.safeParse(JSON.parse(data));
    } catch {
      return;
    }
    if (!parsed.success) {
      return;
    }
    const message = parsed.data;
    if (message.method === Method.event) {
      const event = eventSchema.safeParse(message.params);
      if (event.success) {
        this.onEvent(event.data);
      }
      return;
    }
    const pending = message.id === undefined || message.id === null ? undefined : this.#pending.get(message.id);
    if (pending && message.id !== undefined && message.id !== null) {
      this.#pending.delete(message.id);
      pending.settle(message);
    }
  }
}
