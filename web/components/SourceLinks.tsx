import { useId } from "react";
import { TargetActions } from "../extensions/Mount.tsx";
import { useRegistry } from "../extensions/registry.ts";
import { viewHref, type SourceTarget } from "../app/route-fragment.ts";
import styles from "./SessionHeader/SessionHeader.module.css";

const tabs = new Set(["muxsy.changes", "muxsy.files", "muxsy.widgets"]);

/** A tab for each of the main views, which closes the one that is open, and one menu for the rest and what plugins add, so the row stays the same length. */
export function SourceLinks({
  source,
  current,
  chat,
}: {
  source?: SourceTarget;
  current?: string;
  /** Where the open view closes to. */
  chat?: string;
}) {
  const { views, plugins } = useRegistry();
  const id = useId();

  if (!source) {
    return null;
  }

  const { main = [], more = [] } = Object.groupBy(views, ([view]) =>
    tabs.has(view) ? "main" : "more",
  );

  const open = more.find(([view]) => view === current)?.[1].title;

  const links = (entries: typeof main) =>
    entries.map(([view, { title }]) => {
      const closes = view === current && chat !== undefined;

      return (
        <a
          key={view}
          href={closes ? chat : viewHref(view, source)}
          title={closes ? `Close ${title}` : undefined}
          aria-current={view === current ? "page" : undefined}
        >
          {title}
        </a>
      );
    });

  return (
    <>
      {links(main)}
      {more.length || plugins.some(({ action }) => action) ? (
        <>
          <button
            type="button"
            className={styles.more}
            popoverTarget={id}
            aria-current={open ? "page" : undefined}
          >
            {open ?? "More"}
          </button>
          <div
            id={id}
            popover="auto"
            className={styles.menu}
            role="group"
            aria-label="More views"
            onClick={(event) => event.currentTarget.hidePopover()}
          >
            {links(more)}
            <TargetActions target={source} />
          </div>
        </>
      ) : null}
    </>
  );
}
