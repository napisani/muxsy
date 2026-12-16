// The page's place lives in the URL's fragment, so a reload, a bookmark or
// the back button opens the same tab and selection, and the daemon serves one
// page for every route.
import { useSyncExternalStore } from "react";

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
  return [`#/${view}`, selected, selected ? detail : undefined, detail ? fromAgent : undefined]
    .filter((part) => part !== undefined)
    .map((part, index) => (index === 0 ? part : encodeURIComponent(part ?? "")))
    .join("/");
}

// close leaves what is open in place of opening it, so back does not return to it.
export function close(view: View): void {
  location.replace(href(view));
}

function subscribe(listener: () => void): () => void {
  window.addEventListener("hashchange", listener);
  return () => window.removeEventListener("hashchange", listener);
}

type Cached = { hash: string; route: Route };

let cached: Cached = { hash: "", route: { view: "inbox" } };

// useRoute reads the fragment; one Route object per fragment keeps React's
// snapshot stable.
export function useRoute(): Route {
  return useSyncExternalStore(subscribe, () => {
    if (cached.hash !== location.hash) {
      cached = { hash: location.hash, route: routeOf(location.hash) };
    }
    return cached.route;
  });
}
