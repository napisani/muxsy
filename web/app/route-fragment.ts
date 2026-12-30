import type { Comparison } from "../api/contracts.ts";

export type SourceTarget = {
  session: string;
  pane: string;
  fromAgent?: string;
  comparison?: Comparison;
};

export type View =
  | "inbox"
  | "sessions"
  | "automations"
  | "home"
  | "page"
  | "settings"
  | "new"
  | "fork"
  | "changes"
  | "files"
  | "extension";

const views: readonly View[] = [
  "inbox",
  "sessions",
  "automations",
  "home",
  "page",
  "settings",
  "new",
  "fork",
  "changes",
  "files",
  "extension",
];

function viewOf(name: string | undefined): View {
  return views.find((view) => view === name) ?? "inbox";
}

/** The open view and selection. New session and Changes can return to Inbox. */
export type Route = {
  view: View;
  extension?: string;
  selected?: string;
  window?: string;
  pane?: string;
  fromAgent?: string;
  comparison?: string;
  path?: string;
  line?: number;
  cancelHref?: string;
};

function lineOf(segment: string | undefined): number | undefined {
  return segment && /^\d{1,7}$/.test(segment) ? Number(segment) : undefined;
}

// Each part is one segment of the fragment, encoded whole, so an address
// that holds a slash stays one part.
export function routeOf(hash: string): Route {
  const parts = hash.replace(/^#\/?/, "").split("/");

  try {
    const decoded = parts.map(decodeURIComponent);
    const [view, selected, detail, fromAgent, comparison, path, line] = decoded;

    if (view === "changes" || view === "files") {
      return {
        view,
        selected: selected || undefined,
        pane: detail || undefined,
        fromAgent: fromAgent || undefined,
        comparison: comparison || undefined,
        path,
        line: lineOf(line),
      };
    }

    if (view === "extension") {
      const [, , , , extension, mode] = decoded;

      return {
        view,
        selected,
        pane: detail,
        fromAgent: fromAgent || undefined,
        extension,
        comparison: mode || undefined,
      };
    }

    if (view === "sessions") {
      return {
        view,
        selected: selected || undefined,
        window: detail || undefined,
        pane: fromAgent || undefined,
      };
    }

    if (view === "new" && detail === "inbox") {
      return { view, selected, cancelHref: href("inbox", fromAgent) };
    }

    return {
      view: viewOf(view),
      selected: selected || undefined,
      window: detail || undefined,
      fromAgent: fromAgent || undefined,
    };
  } catch {
    return { view: viewOf(parts[0]) };
  }
}

function fragment(view: View, segments: (string | undefined)[]): string {
  const last = segments.findLastIndex(
    (part) => part !== undefined && part !== "",
  );

  return [
    `#/${view}`,
    ...segments
      .slice(0, last + 1)
      .map((part) => encodeURIComponent(part ?? "")),
  ].join("/");
}

export function href(
  view: View,
  selected?: string,
  detail?: string,
  fromAgent?: string,
): string {
  return fragment(view, [selected, detail, fromAgent]);
}

export function viewHref(id: string, target: SourceTarget) {
  if (id === "muxsy.files" || id === "muxsy.changes") {
    return sourceHref(id === "muxsy.files" ? "files" : "changes", target);
  }

  return fragment("extension", [
    target.session,
    target.pane,
    target.fromAgent,
    id,
    target.comparison,
  ]);
}

export function sourceHref(
  view: "files" | "changes",
  target: SourceTarget,
  path?: string,
  line?: number,
): string {
  const comparison =
    target.comparison === "worktree" ? undefined : target.comparison;

  return fragment(view, [
    target.session,
    target.pane,
    target.fromAgent,
    comparison,
    path,
    path && line ? String(line) : undefined,
  ]);
}
