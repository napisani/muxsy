// The sessions list's rules, as the picker's core keeps them: the category
// tabs, the filter, and the three sort orders.
import type { Session } from "../../api/contracts.ts";
import type { Facets } from "../../model/facet.ts";
import {
  byRecency,
  compareReviews,
  compareText as compare,
} from "../../model/present.ts";

import { SortOrder } from "../../model/preferences.ts";
import {
  factsMatch,
  searchFacts,
  searchMatches,
  searchNames,
} from "../../model/search.ts";

const cycle: SortOrder[] = [
  SortOrder.recency,
  SortOrder.branch,
  SortOrder.review,
];

export function parseSort(value: string | undefined): SortOrder {
  const lower = (value ?? "").trim().toLowerCase();

  return cycle.find((order) => order === lower) ?? SortOrder.recency;
}

export const sortLabel = {
  [SortOrder.recency]: "Recent",
  [SortOrder.branch]: "Branch",
  [SortOrder.review]: "Review",
} satisfies Record<SortOrder, string>;

/** The tab a session is under: its value of the category facet. */
export function categoryOf(rules: Facets, session: Session): string {
  return rules.of(session.facets ?? {}, "category")[0] ?? "";
}

/** Rows the query finds by name, then those it finds only by what is known about them. */
export function filterRows(rows: readonly Session[], query: string): Session[] {
  const { name = [], fact = [] } = Object.groupBy(rows, (session) => {
    if (searchMatches(query, ...searchNames(session))) {
      return "name";
    }

    return factsMatch(query, searchFacts(session)) ? "fact" : "none";
  });

  return [...name, ...fact];
}

function branchKey(session: Session): string {
  return (session.metadata.line || session.name).toLowerCase();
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
    case SortOrder.review:
      return recent.toSorted((a, b) => {
        const left = a.metadata.review?.id;
        const right = b.metadata.review?.id;

        if (left === right) {
          return compare(branchKey(a), branchKey(b));
        }

        if (!left || !right) {
          return left ? -1 : 1;
        }

        return compareReviews(left, right);
      });
  }

  return recent;
}

// visibleRows is one tab's sessions, in the sort order and filtered.
export function visibleRows(
  all: readonly Session[],
  rules: Facets,
  tab: string,
  query: string,
  order: SortOrder,
): Session[] {
  const rows = all.filter(
    (session) => !session.hidden && categoryOf(rules, session) === tab,
  );

  return filterRows(sortRows(rows, order), query);
}
