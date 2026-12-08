// A browser pairs with a daemon as another host does: it trades a one-time
// code for a token, keeps the token, and buys a ticket with it for each
// WebSocket (docs/api.md, "Other hosts").
import type { z } from "zod";
import { PROTOCOL, pairTokenSchema, ticketSchema } from "./contracts.ts";

export type Pairing = z.output<typeof pairTokenSchema>;

/** Takes the one-time code out of the current pairing link and browser history. */
export function takePairCode(replacementHash = ""): string | undefined {
  if (!location.hash.startsWith("#pair=")) {
    return undefined;
  }
  const code = new URLSearchParams(location.hash.slice(1)).get("pair") || undefined;
  history.replaceState(null, "", `${location.pathname}${location.search}${replacementHash}`);
  return code;
}

/** Reads a pairing for this origin. The key separates apps, not their privileges. */
export function storedPairing(key: string): Pairing | undefined {
  try {
    const parsed = pairTokenSchema.safeParse(JSON.parse(localStorage.getItem(key) ?? "null"));
    return parsed.success ? parsed.data : undefined;
  } catch {
    return undefined;
  }
}

// Refused is the daemon turning down a code or a token.
export class Refused extends Error {
  constructor(message: string) {
    super(message);
    this.name = "Refused";
  }
}

// FETCH_TIMEOUT_MS bounds a request a network drops without saying so.
export const FETCH_TIMEOUT_MS = 10_000;

/** Reads the daemon response and its body within one deadline. */
export async function fetchWithin<T>(path: string, init: RequestInit, read: (response: Response) => Promise<T>): Promise<T> {
  const abort = new AbortController();
  const timer = setTimeout(() => abort.abort(new Error(`${path} got no answer in time`)), FETCH_TIMEOUT_MS);
  const signal = init.signal ? AbortSignal.any([init.signal, abort.signal]) : abort.signal;
  try {
    return await read(await fetch(path, { ...init, signal }));
  } finally {
    clearTimeout(timer);
  }
}

async function post<T extends z.ZodType>(path: string, schema: T, init: RequestInit): Promise<z.output<T>> {
  const headers = new Headers(init.headers);
  headers.set("Muxsy-Protocol", PROTOCOL);
  headers.set("Content-Type", "application/json");
  return fetchWithin(path, { ...init, method: "POST", headers }, async (response) => {
    if (response.status === 401) {
      throw new Refused((await response.text()).trim() || "the daemon refused");
    }
    if (!response.ok) {
      throw new Error(`${path}: ${response.status} ${(await response.text()).trim()}`);
    }
    return schema.parse(await response.json());
  });
}

/** Exchanges a one-time code for credentials without storing them. */
export function pair(code: string, signal: AbortSignal): Promise<Pairing> {
  return post("/v1/pair", pairTokenSchema, { body: JSON.stringify({ code: code.trim() }), signal });
}

export async function buyTicket(pairing: Pairing, signal?: AbortSignal): Promise<string> {
  const response = await post("/v1/ticket", ticketSchema, { headers: { Authorization: `Bearer ${pairing.token}` }, body: "{}", signal });
  return response.ticket;
}
