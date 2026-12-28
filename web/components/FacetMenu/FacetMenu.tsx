import { useId } from "react";
import type { FacetView } from "../../hooks/useFacetView.ts";
import type { Facets, FacetValues } from "../../model/facet.ts";
import { Icon } from "../Icon/Icon.tsx";
import styles from "./FacetMenu.module.css";

type Menu = {
  rules: Facets;
  /** The values of each row the list could show. */
  rows: readonly FacetValues[];
  view: FacetView;
  /** Facets the list already offers another way, as its tabs do. */
  without?: readonly string[];
  /** Facets the list already groups by. */
  grouped?: readonly string[];
  /** Facets to offer grouping by even while no row has them. */
  always?: readonly string[];
};

function keysOf({ rules, rows, view, without = [] }: Menu): string[] {
  const chosen = Object.keys(view.selected).filter(
    (key) => view.selected[key]?.length,
  );

  // A choice made elsewhere stays listed, so it can always be undone.
  const offered = rules.keys(rows).filter((key) => !without.includes(key));

  return [...new Set([...offered, ...chosen])];
}

/** Choose facet values to keep, and the facet to group the list by. */
export function FacetMenu(menu: Menu) {
  const { rules, rows, view, grouped = [], always = [] } = menu;
  const id = useId();
  const keys = keysOf(menu);
  const count = keys.flatMap((key) => view.selected[key] ?? []).length;

  return (
    <>
      <button
        type="button"
        className={styles.button}
        popoverTarget={id}
        aria-label="Filter and group"
        title="Filter and group"
        data-active={count > 0 || view.group !== ""}
      >
        <Icon name="filter" />
      </button>
      <div
        id={id}
        className={styles.menu}
        popover="auto"
        role="group"
        aria-label="Filter and group"
      >
        <label className={styles.group}>
          Group by
          <select
            value={view.group}
            onChange={(event) => view.setGroup(event.target.value)}
          >
            <option value="">Nothing</option>
            {[...new Set([...always, ...keys])].flatMap((key) =>
              grouped.includes(key)
                ? []
                : [
                    <option key={key} value={key}>
                      {rules.title(key)}
                    </option>,
                  ],
            )}
          </select>
        </label>
        {keys.map((key) => {
          const present = rules.group(rows, (row) => row, key);
          const chosen = view.selected[key] ?? [];

          // A chosen value no row has now stays listed, so it can be undone.
          const gone = chosen
            .filter((value) => !present.some((group) => group.value === value))
            .map((value) => ({
              value,
              title: rules.valueTitle(key, value),
              rows: [],
            }));

          return (
            <fieldset key={key} className={styles.facet}>
              <legend>{rules.title(key)}</legend>
              {[...present, ...gone].map((group) => (
                <label key={group.value}>
                  <input
                    type="checkbox"
                    checked={chosen.includes(group.value)}
                    onChange={() => view.toggle(key, group.value)}
                  />
                  <span>{group.title}</span>
                  <small>{group.rows.length}</small>
                </label>
              ))}
            </fieldset>
          );
        })}
      </div>
    </>
  );
}

/** What is filtered out, each choice removable, under the list's toolbar. */
export function FacetChips({
  shown,
  total,
  ...menu
}: Menu & { shown: number; total: number }) {
  const { rules, view } = menu;

  const chosen = keysOf(menu).flatMap((key) =>
    (view.selected[key] ?? []).map((value) => ({ key, value })),
  );

  return (
    <>
      {view.unsaved ? (
        <p className={styles.unsaved} role="alert">
          Could not remember this filter.
        </p>
      ) : null}
      {chosen.length ? (
        <div className={styles.chips} role="group" aria-label="Active filters">
          <span>
            Showing {shown} of {total}
          </span>
          {chosen.map(({ key, value }) => (
            <button
              key={`${key}=${value}`}
              type="button"
              aria-label={`Remove filter ${rules.title(key)}: ${rules.valueTitle(key, value)}`}
              onClick={() => view.toggle(key, value)}
            >
              {rules.valueTitle(key, value)} <Icon name="close" size="sm" />
            </button>
          ))}
          <button type="button" onClick={view.clear}>
            Clear
          </button>
        </div>
      ) : null}
    </>
  );
}
