// The sessions list's rules, as the picker's core keeps them: the category
// tabs, the filter, and the three sort orders.
import { LOCAL_HOST, type Session } from "../../api/contracts.ts";
import type { Facets } from "../../model/facet.ts";
import { byRecency, compareText as compare } from "../../model/present.ts";

import { SortOrder } from "../../model/preferences.ts";
import { searchMatches } from "../../model/search.ts";

const cycle: SortOrder[] = [
  SortOrder.recency,
  SortOrder.branch,
  SortOrder.prNumber,
];

export function parseSort(value: string | undefined): SortOrder {
  const lower = (value ?? "").trim().toLowerCase();

  return cycle.find((order) => order === lower) ?? SortOrder.recency;
}

export const sortLabel = {
  [SortOrder.recency]: "Recent",
  [SortOrder.branch]: "Branch",
  [SortOrder.prNumber]: "PR number",
} satisfies Record<SortOrder, string>;

/** The tab a session is under: its value of the category facet. */
export function categoryOf(rules: Facets, session: Session): string {
  return rules.of(session.facets ?? {}, "category")[0] ?? "";
}

export function matches(session: Session, query: string): boolean {
  const number = session.metadata.pull_request.number ?? 0;

  return searchMatches(
    query,
    session.name,
    session.host !== LOCAL_HOST ? session.host : "",
    number > 0 ? String(number) : "",
  );
}

function branchKey(session: Session): string {
  return (session.metadata.branch || session.name).toLowerCase();
}

export function sortRows(
  rows: readonly Session[],
  order: SortOrder,
): Session[] {
  const recent = byRecency(rows);

  switch (order) {
    case SortOrder.branch:
      return recent.toSorted(
        (a, b) =>
          compare(branchKey(a), branchKey(b)) ||
          compare(a.name.toLowerCase(), b.name.toLowerCase()),
      );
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
export function visibleRows(
  all: readonly Session[],
  rules: Facets,
  tab: string,
  query: string,
  order: SortOrder,
): Session[] {
  const rows = all.filter(
    (session) =>
      !session.hidden &&
      categoryOf(rules, session) === tab &&
      matches(session, query),
  );

  return sortRows(rows, order);
}
