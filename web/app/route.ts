// The page's place lives in the URL's fragment, so a reload, a bookmark or
// the back button opens the same tab and selection, and the daemon serves one
// page for every route.
import { useSyncExternalStore } from "react";

export type View = "inbox" | "sessions" | "automations" | "new" | "fork" | "changes";

const views: readonly View[] = ["inbox", "sessions", "automations", "new", "fork", "changes"];

function viewOf(name: string | undefined): View {
  return views.find((view) => view === name) ?? "inbox";
}

// Route is a view and what is open in it: an agent's address in the inbox or
// the fork form, a session's host/short_id in sessions, and one of its
// windows, an automation's address in automations; the new-session form
// opens on a host. Changes names a session and pane, with an optional return
// address in the Inbox.
export type Route = { view: View; selected?: string; window?: string; fromAgent?: string };

// Each part is one segment of the fragment, encoded whole, so an address
// that holds a slash stays one part.
export function routeOf(hash: string): Route {
  const parts = hash.replace(/^#\/?/, "").split("/");
  try {
    const [view, selected, window, fromAgent] = parts.map(decodeURIComponent);
    return { view: viewOf(view), selected: selected || undefined, window: window || undefined, fromAgent: fromAgent || undefined };
  } catch {
    return { view: viewOf(parts[0]) };
  }
}

export function href(view: View, selected?: string, window?: string, fromAgent?: string): string {
  return [`#/${view}`, selected, selected ? window : undefined, window ? fromAgent : undefined]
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
