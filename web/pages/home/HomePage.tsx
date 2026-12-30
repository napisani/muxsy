import { Schema } from "effect";
import { LOCAL_HOST, Method, type Widget } from "../../api/contracts.ts";
import { href } from "../../app/route.ts";
import type { HostParts } from "../../extensions/contracts.ts";
import { HostPart, HomeTiles } from "../../extensions/Mount.tsx";
import { useRegistry } from "../../extensions/registry.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { useWidgetAction } from "../../extensions/Widgets/useWidgetAction.ts";
import { WidgetFrame } from "../../extensions/Widgets/WidgetFrame.tsx";
import { qualified } from "../../model/present.ts";
import styles from "./HomePage.module.css";
import { usePinnedWidgets } from "./usePinnedWidgets.ts";

function HomeHeader({ pages }: HostParts["muxsy.home/header"]) {
  return (
    <>
      <h1>Home</h1>
      {pages.length > 0 ? (
        <nav className={styles.pages} aria-label="Plugin pages">
          {pages.map(({ id, title }) => (
            <a key={id} href={href("page", id)}>
              {title}
            </a>
          ))}
        </nav>
      ) : null}
    </>
  );
}

/** The widgets a person pinned to this host: each outlives the Session it came from. */
export function HomePage() {
  const { items, problem, refresh } = usePinnedWidgets();

  const pages = useRegistry().plugins.flatMap(({ id, page }) =>
    page ? [{ id, title: page.title }] : [],
  );

  if (problem) {
    return <p role="status">{problem}</p>;
  }

  if (!items) {
    return <p role="status">Reading Home…</p>;
  }

  return (
    <div className={styles.home}>
      <HostPart
        name="muxsy.home/header"
        original={HomeHeader}
        model={{ pages }}
      />
      <HomeTiles />
      {items.length === 0 ? (
        <p className={styles.hint} role="status">
          Nothing is pinned. Choose “Pin to Home” from a widget’s actions to
          keep it here after its session closes.
        </p>
      ) : (
        <ul className={styles.grid}>
          {items.map((item) => (
            <Pinned
              key={`${item.id}:${item.revision}`}
              item={item}
              refresh={refresh}
            />
          ))}
        </ul>
      )}
    </div>
  );
}

function Pinned({ item, refresh }: { item: Widget; refresh: () => void }) {
  const store = useDaemonStore();
  const { busy, problem, perform } = useWidgetAction();
  const { id, revision } = item;

  return (
    <li className={styles.card} aria-label={item.title}>
      <header>
        <h2>{item.title}</h2>
        <button
          type="button"
          disabled={busy}
          onClick={() =>
            perform(
              store.call(
                Method.widgetUnpin,
                { id, revision },
                Schema.Struct({}),
                10_000,
              ),
              refresh,
            )
          }
        >
          Unpin
        </button>
      </header>
      {problem ? <p role="alert">{problem}</p> : null}
      <WidgetFrame
        item={item}
        host={LOCAL_HOST}
        address={
          item.identity ? qualified(LOCAL_HOST, item.identity) : undefined
        }
        refresh={refresh}
        fit
      />
    </li>
  );
}
