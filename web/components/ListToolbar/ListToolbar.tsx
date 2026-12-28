import { useId, type ReactNode } from "react";
import { Icon } from "../Icon/Icon.tsx";
import { ListFilter } from "../ListFilter/ListFilter.tsx";
import styles from "./ListToolbar.module.css";

/** What stays at the top of a list of sessions or agents: its filter, New, its options and any tabs. */
export function ListToolbar({
  filter,
  query,
  onQuery,
  newHref,
  options,
  children,
}: {
  filter: string;
  query: string;
  onQuery: (query: string) => void;
  newHref: string;
  options: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className={styles.toolbar}>
      <div className={styles.controls}>
        <ListFilter
          label={filter}
          placeholder={filter}
          query={query}
          onChange={onQuery}
        />
        <a
          className={styles.button}
          href={newHref}
          aria-label="New session"
          title="New session"
        >
          <Icon name="plus" />
        </a>
        {options}
      </div>
      {children}
    </div>
  );
}

/** The menu of a list's own settings. active marks a setting away from its default. */
export function ListOptions({
  label,
  active,
  children,
}: {
  label: string;
  active: boolean;
  children: ReactNode;
}) {
  const id = useId();

  return (
    <>
      <button
        type="button"
        className={styles.button}
        popoverTarget={id}
        aria-label={label}
        title={label}
        data-active={active}
      >
        <Icon name="sliders" />
      </button>
      <div
        id={id}
        className={styles.options}
        popover="auto"
        role="group"
        aria-label={label}
      >
        {children}
      </div>
    </>
  );
}
