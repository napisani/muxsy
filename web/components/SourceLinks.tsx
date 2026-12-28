import { useId } from "react";
import { TargetActions } from "../extensions/Mount.tsx";
import { useRegistry } from "../extensions/registry.ts";
import { viewHref, type SourceTarget } from "../app/route-fragment.ts";
import styles from "./SessionHeader/SessionHeader.module.css";

/** A tab for each of muxsy's own views, and one menu for what plugins add, so the row stays the same length. */
export function SourceLinks({
  source,
  current,
}: {
  source?: SourceTarget;
  current?: string;
}) {
  const { views, plugins } = useRegistry();
  const id = useId();

  if (!source) {
    return null;
  }

  const { own = [], added = [] } = Object.groupBy(views, ([view]) =>
    view.startsWith("muxsy.") ? "own" : "added",
  );

  const open = added.find(([view]) => view === current)?.[1].title;

  const links = (entries: typeof own) =>
    entries.map(([view, { title }]) => (
      <a
        key={view}
        href={viewHref(view, source)}
        aria-current={view === current ? "page" : undefined}
      >
        {title}
      </a>
    ));

  return (
    <>
      {links(own)}
      {added.length || plugins.some(({ action }) => action) ? (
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
            {links(added)}
            <TargetActions target={source} />
          </div>
        </>
      ) : null}
    </>
  );
}
