// The facet rules, as internal/ui/present/facet.go keeps them: the daemon
// defines the built-in facets, any other key is a label, and testdata/facets.json
// holds both sides to the same filtering and grouping.
import type { Facet, Session, Agent } from "../api/contracts.ts";
import { compareText, hostOf } from "./present.ts";

export type FacetValues = Readonly<Record<string, readonly string[]>>;

/** The values chosen for each facet; "" chooses rows without one. */
export type Selection = Readonly<Record<string, readonly string[]>>;

export function mergeFacets(...parts: readonly (FacetValues | undefined)[]) {
  const merged = new Map<string, string[]>();

  for (const part of parts) {
    for (const [key, values] of Object.entries(part ?? {})) {
      merged.set(key, [...new Set([...(merged.get(key) ?? []), ...values])]);
    }
  }

  return Object.fromEntries(merged);
}

/** Where value is in values, ignoring case, or -1. */
export function indexFold(
  values: readonly string[],
  value: string | undefined,
): number {
  const lower = value?.toLowerCase();

  return values.findIndex((known) => known.toLowerCase() === lower);
}

export type FacetGroup<Row> = {
  value: string;
  title: string;
  rows: Row[];
};

export function facets(definitions: readonly Facet[]) {
  const def = (key: string): Facet =>
    definitions.find((facet) => facet.key === key) ?? {
      key,
      title: key,
      none: `No ${key}`,
    };

  function resolve(facet: Facet, value: string): string {
    if (value === "") {
      return facet.default ?? "";
    }

    if (!facet.other) {
      return value;
    }

    const known = facet.values ?? [];

    return known[indexFold(known, value)] ?? facet.other;
  }

  /** A row's values of key as its definition reads them, [""] for none. */
  function of(row: FacetValues, key: string): string[] {
    const facet = def(key);
    const held = Object.hasOwn(row, key) ? (row[key] ?? []) : [];

    const resolved = [
      ...new Set(held.flatMap((value) => resolve(facet, value) || [])),
    ];

    return resolved.length ? resolved : [""];
  }

  const values = (key: string): readonly string[] => def(key).values ?? [];

  /** Whether the row's value of a closed facet is none it knows. */
  function unlisted(row: FacetValues, key: string): boolean {
    const { other } = def(key);

    return (
      other !== undefined &&
      !values(key).includes(other) &&
      of(row, key).includes(other)
    );
  }

  /** key's values as quick filters: every known one, and other while used. */
  function tabs(key: string, rows: readonly FacetValues[]): string[] {
    const { other } = def(key);

    return other !== undefined && rows.some((row) => unlisted(row, key))
      ? [...values(key), other]
      : [...values(key)];
  }

  const matches = (row: FacetValues, selected: Selection) =>
    Object.entries(selected).every(
      ([key, wanted]) =>
        wanted.length === 0 ||
        of(row, key).some((value) => wanted.includes(value)),
    );

  function valueTitle(key: string, value: string): string {
    const facet = def(key);

    if (value === "") {
      return facet.none ?? "";
    }

    return facet.names?.[value] ?? value;
  }

  /** The facets some row has a value of: built-in ones first, then labels. */
  function keys(rows: readonly FacetValues[]): string[] {
    const found = new Set(
      rows.flatMap((row) =>
        Object.keys(row).filter((key) => of(row, key)[0] !== ""),
      ),
    );

    const builtIn = definitions.flatMap(({ key }) =>
      found.delete(key) ? [key] : [],
    );

    return [...builtIn, ...[...found].toSorted(compareText)];
  }

  /** Rows under each of their values of key, so one with two is in two groups. */
  function group<Row>(
    rows: readonly Row[],
    facetsOf: (row: Row) => FacetValues,
    key: string,
  ): FacetGroup<Row>[] {
    const members = new Map<string, Row[]>();

    for (const row of rows) {
      for (const value of of(facetsOf(row), key)) {
        members.set(value, [...(members.get(value) ?? []), row]);
      }
    }

    const { other } = def(key);
    const known = values(key);

    const rank = (value: string) => {
      if (value === "") {
        return known.length + 2;
      }

      const index = known.indexOf(value);

      if (index >= 0) {
        return index;
      }

      return value === other ? known.length : known.length + 1;
    };

    return [...members]
      .toSorted(
        ([a], [b]) =>
          rank(a) - rank(b) ||
          compareText(a.toLowerCase(), b.toLowerCase()) ||
          compareText(a, b),
      )
      .map(([value, grouped]) => ({
        value,
        title: valueTitle(key, value),
        rows: grouped,
      }));
  }

  return {
    of,
    values,
    unlisted,
    tabs,
    matches,
    keys,
    group,
    valueTitle,
    title: (key: string) => def(key).title,
  };
}

export type Facets = ReturnType<typeof facets>;

/** A session's values with those of the agents in its panes. */
export function sessionFacets(
  agents: readonly Agent[],
): (session: Session) => FacetValues {
  const inPane = new Map<string, FacetValues>();

  for (const agent of agents) {
    const pane = `${hostOf(agent.host)}\0${agent.pane}`;

    if (!inPane.has(pane)) {
      inPane.set(pane, agent.facets ?? {});
    }
  }

  return (session) =>
    mergeFacets(
      session.facets,
      ...session.windows.flatMap((window) =>
        window.panes.map((pane) =>
          inPane.get(`${hostOf(session.host)}\0${pane.id}`),
        ),
      ),
    );
}
