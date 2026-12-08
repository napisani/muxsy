// The sessions list's rules, as the picker's core keeps them: categories and
// their default, the filter, and the three sort orders.
import { LOCAL_HOST, type Session } from "../../api/contracts.ts";
import { byRecency, compareText as compare } from "../../model/present.ts";

import { SortOrder } from "../../model/preferences.ts";

const cycle: SortOrder[] = [SortOrder.recency, SortOrder.branch, SortOrder.prNumber];

export function parseSort(value: string | undefined): SortOrder {
  const lower = (value ?? "").trim().toLowerCase();
  return cycle.find((order) => order === lower) ?? SortOrder.recency;
}

export function nextSort(order: SortOrder): SortOrder {
  return cycle[(cycle.indexOf(order) + 1) % cycle.length] ?? SortOrder.recency;
}

export const sortLabel = {
  [SortOrder.recency]: "Recent",
  [SortOrder.branch]: "Branch",
  [SortOrder.prNumber]: "PR number",
} satisfies Record<SortOrder, string>;

// categoriesOf is the tabs in order; the daemon's empty list is one unnamed tab.
export function categoriesOf(names: readonly string[]): string[] {
  return names.length > 0 ? [...names] : [""];
}

// resolveCategory is the tab a session's category falls in: an unset or
// unknown one is the first.
export function resolveCategory(tabs: readonly string[], value: string | undefined): string {
  const lower = (value ?? "").toLowerCase();
  return tabs.find((tab) => tab.toLowerCase() === lower) ?? tabs[0] ?? "";
}

// matches keeps a row whose name, remote host or pull request number holds
// query, ignoring case.
export function matches(session: Session, query: string): boolean {
  const lower = query.trim().toLowerCase();
  if (!lower) {
    return true;
  }
  const number = session.metadata.pull_request.number ?? 0;
  return session.name.toLowerCase().includes(lower) ||
    (session.host !== LOCAL_HOST && session.host.toLowerCase().includes(lower)) ||
    (number > 0 && String(number).includes(lower));
}

function branchKey(session: Session): string {
  return (session.metadata.branch || session.name).toLowerCase();
}

export function sortRows(rows: readonly Session[], order: SortOrder): Session[] {
  const recent = byRecency(rows);
  switch (order) {
    case SortOrder.branch:
      return recent.toSorted((a, b) => compare(branchKey(a), branchKey(b)) || compare(a.name.toLowerCase(), b.name.toLowerCase()));
    case SortOrder.prNumber:
      return recent.toSorted((a, b) => {
        const left = a.metadata.pull_request.number ?? 0;
        const right = b.metadata.pull_request.number ?? 0;
        if (left === right || (left !== 0 && right !== 0)) {
          return left - right || compare(branchKey(a), branchKey(b));
        }
        return left === 0 ? 1 : -1;
      });
  }
  return recent;
}

// visibleRows is one tab's sessions, filtered and in the sort order.
export function visibleRows(all: readonly Session[], tabs: readonly string[], tab: string, query: string, order: SortOrder): Session[] {
  const rows = all.filter((session) => !session.hidden && resolveCategory(tabs, session.category) === tab && matches(session, query));
  return sortRows(rows, order);
}

