// The page's place lives in the URL's fragment, so a reload, a bookmark or
// the back button opens the same tab and selection, and the daemon serves one
// page for every route.
import { useAtomValue } from "@effect/atom-react";
import { Effect, Stream } from "effect";
import { AsyncResult, Atom } from "effect/reactivity";

export type View = "inbox" | "sessions" | "automations" | "settings" | "new" | "fork" | "changes";

const views: readonly View[] = ["inbox", "sessions", "automations", "settings", "new", "fork", "changes"];

function viewOf(name: string | undefined): View {
  return views.find((view) => view === name) ?? "inbox";
}

/** The open view and selection. New session and Changes can return to Inbox. */
export type Route = { view: View; selected?: string; window?: string; fromAgent?: string; comparison?: string; cancelHref?: string };

// Each part is one segment of the fragment, encoded whole, so an address
// that holds a slash stays one part.
export function routeOf(hash: string): Route {
  const parts = hash.replace(/^#\/?/, "").split("/");

  try {
    const [view, selected, detail, fromAgent, comparison] = parts.map(decodeURIComponent);

    if (view === "changes" && comparison) {
      return { view, selected, window: detail, fromAgent: fromAgent || undefined, comparison };
    }

    if (view === "new" && detail === "inbox") {
      return { view, selected, cancelHref: href("inbox", fromAgent) };
    }

    return { view: viewOf(view), selected: selected || undefined, window: detail || undefined, fromAgent: fromAgent || undefined };
  } catch {
    return { view: viewOf(parts[0]) };
  }
}

export function href(view: View, selected?: string, detail?: string, fromAgent?: string): string {
  const segments = [selected, selected ? detail : undefined, detail ? fromAgent : undefined];

  return [`#/${view}`, ...segments.flatMap((part) => part === undefined ? [] : [encodeURIComponent(part)])].join("/");
}

// close leaves what is open in place of opening it, so back does not return to it.
export function close(view: View): void {
  location.replace(href(view));
}

const route = Atom.make(Stream.unwrap(Effect.sync(() => Stream.fromEventListener(window, "hashchange").pipe(
  Stream.map(() => routeOf(location.hash)),
  Stream.prepend([routeOf(location.hash)]),
))));

/** Reads the same fragment for all views without installing a listener per view. */
export function useRoute(): Route {
  return AsyncResult.getOrElse(useAtomValue(route), () => routeOf(location.hash));
}
