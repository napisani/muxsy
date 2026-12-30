import { useId, type ReactNode } from "react";
import { Icon, type IconName } from "../Icon/Icon.tsx";
import { ListFilter } from "../ListFilter/ListFilter.tsx";
import styles from "./ListToolbar.module.css";

/** What stays at the top of a list of sessions or agents: its search, New, its options and any tabs. */
export function ListToolbar({
  search,
  query,
  onQuery,
  newHref,
  options,
  children,
}: {
  /** The search box's name, which is also its placeholder. */
  search: string;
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
          label={search}
          placeholder={search}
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

/** A list's own menu: sliders for how it is shown, more for what is done to its rows. active marks a setting away from its default. */
export function ListOptions({
  label,
  icon,
  active,
  children,
}: {
  label: string;
  icon: Extract<IconName, "sliders" | "more">;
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
        <Icon name={icon} />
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
