export type View = "inbox" | "sessions" | "automations" | "settings" | "new" | "fork" | "changes" | "files";

const views: readonly View[] = ["inbox", "sessions", "automations", "settings", "new", "fork", "changes", "files"];

function viewOf(name: string | undefined): View {
  return views.find((view) => view === name) ?? "inbox";
}

/** The open view and selection. New session and Changes can return to Inbox. */
export type Route = { view: View; selected?: string; window?: string; pane?: string; fromAgent?: string; comparison?: string; path?: string; line?: number; cancelHref?: string };

function lineOf(segment: string | undefined): number | undefined {
  return segment && /^\d{1,7}$/.test(segment) ? Number(segment) : undefined;
}

// Each part is one segment of the fragment, encoded whole, so an address
// that holds a slash stays one part.
export function routeOf(hash: string): Route {
  const parts = hash.replace(/^#\/?/, "").split("/");

  try {
    const [view, selected, detail, fromAgent, comparison, path, line] = parts.map(decodeURIComponent);

    if ((view === "changes" || view === "files") && (comparison || path)) {
      return { view, selected: selected || undefined, window: detail || undefined, fromAgent: fromAgent || undefined, comparison: comparison || undefined, path, line: lineOf(line) };
    }

    if (view === "sessions") {
      return { view, selected: selected || undefined, window: detail || undefined, pane: fromAgent || undefined };
    }

    if (view === "new" && detail === "inbox") {
      return { view, selected, cancelHref: href("inbox", fromAgent) };
    }

    return { view: viewOf(view), selected: selected || undefined, window: detail || undefined, fromAgent: fromAgent || undefined };
  } catch {
    return { view: viewOf(parts[0]) };
  }
}

function fragment(view: View, segments: (string | undefined)[]): string {
  const last = segments.findLastIndex((part) => part !== undefined && part !== "");

  return [`#/${view}`, ...segments.slice(0, last + 1).map((part) => encodeURIComponent(part ?? ""))].join("/");
}

export function href(view: View, selected?: string, detail?: string, fromAgent?: string): string {
  return fragment(view, [selected, detail, fromAgent]);
}

export function sourceHref(view: "files" | "changes", route: Route, path?: string, line?: number): string {
  const comparison = route.comparison === "worktree" ? undefined : route.comparison;

  return fragment(view, [route.selected, route.window, route.fromAgent, comparison, path, path && line ? String(line) : undefined]);
}
