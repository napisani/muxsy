import { describe, expect, it } from "bun:test";
import fixture from "../../internal/ui/present/testdata/facets.json";
import { facets, mergeFacets, type FacetValues } from "./facet.ts";

const rules = facets(fixture.definitions);

// SAFETY: every part is a facet map; JSON typing infers each row's own keys.
const rows = fixture.rows.map((row) => ({
  id: row.id,
  values: mergeFacets(...(row.parts as FacetValues[])),
}));

describe("facets, as the picker filters and groups", () => {
  it("lists the facets the rows have", () => {
    expect(rules.keys(rows.map((row) => row.values))).toEqual(fixture.keys);
  });

  it.each(fixture.matches)("matches $selected", ({ selected, ids }) => {
    // SAFETY: each selection is a facet map; JSON typing infers its own keys.
    const matched = rows.filter((row) =>
      rules.matches(row.values, selected as Record<string, string[]>),
    );

    expect(matched.map((row) => row.id)).toEqual(ids);
  });

  it.each(fixture.tabs)("offers $tabs as $key tabs", ({ key, ids, tabs }) => {
    const shown = rows.filter((row) => ids.includes(row.id));

    expect(
      rules.tabs(
        key,
        shown.map((row) => row.values),
      ),
    ).toEqual(tabs);
  });

  it.each(fixture.groups)("groups by $key", ({ key, groups }) => {
    expect(
      rules
        .group(rows, (row) => row.values, key)
        .map((group) => [
          group.value,
          group.title,
          group.rows.map((row) => row.id),
        ]),
    ).toEqual(groups);
  });
});
