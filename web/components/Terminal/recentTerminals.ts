import { Effect } from "effect";
import type { PaneAddress } from "../../api/terminal.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import type { WebDaemon } from "../../hooks/useDaemon.ts";
import { PaneTerminal } from "./paneTerminal.ts";

// Each costs the host a stream, of which a pairing may hold sixteen.
const KEPT = 4;
const KEEP_FOR = "2 minutes";

type Kept = { terminal: PaneTerminal; cancelExpiry: () => void };

// The longest unseen first.
const stores = new WeakMap<WebDaemon, Map<string, Kept>>();

function keptBy(store: WebDaemon): Map<string, Kept> {
  const kept = stores.get(store) ?? new Map<string, Kept>();
  stores.set(store, kept);

  return kept;
}

// A pane's id is its host's alone.
const keyOf = ({ host, pane }: PaneAddress) => `${host}/${pane}`;

/** The pane's terminal, still open if it was shown lately. */
export function takeTerminal(
  store: WebDaemon,
  address: PaneAddress,
): PaneTerminal {
  const kept = keptBy(store);
  const key = keyOf(address);
  const found = kept.get(key);

  if (!found) {
    return new PaneTerminal(store, address);
  }

  kept.delete(key);
  found.cancelExpiry();

  if (found.terminal.ended) {
    found.terminal.dispose();

    return new PaneTerminal(store, address);
  }

  return found.terminal;
}

/** Keeps a terminal no longer shown open for a while, in case the person comes back to it. */
export function keepTerminal(store: WebDaemon, terminal: PaneTerminal): void {
  const kept = keptBy(store);
  const key = keyOf(terminal.address);

  const drop = (dropped: string) => {
    const found = kept.get(dropped);
    kept.delete(dropped);
    found?.cancelExpiry();
    found?.terminal.dispose();
  };

  // Its pane closed, or another view of the same pane was kept already.
  if (terminal.ended || kept.has(key)) {
    terminal.dispose();

    return;
  }

  terminal.hide();
  kept.set(key, {
    terminal,
    cancelExpiry: mountEffect(
      Effect.sleep(KEEP_FOR).pipe(Effect.andThen(Effect.sync(() => drop(key)))),
    ),
  });

  for (const oldest of [...kept.keys()].slice(0, -KEPT)) {
    drop(oldest);
  }
}
