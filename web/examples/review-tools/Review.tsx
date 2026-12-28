import { useState } from "react";
import {
  PartMount,
  useFindPaths,
  useRoot,
  useViewAvailable,
  type Checkout,
  type SelectionProps,
  type TreeProps,
  type Replacement,
  type ViewProps,
} from "@muxsy/sdk";
import styles from "./review.module.css";

function Reader({
  source,
  paths,
  target,
  initial,
  label,
}: {
  source: Checkout;
  paths: readonly string[];
  target: ViewProps["target"];
  initial: string;
  label: string;
}) {
  const [path, setPath] = useState(initial);

  const [positions] = useState(
    () => new Map<string, { page: number; top: number }>(),
  );

  return (
    <section className={styles.reader}>
      <select
        aria-label={label}
        value={path}
        onChange={(event) => setPath(event.target.value)}
      >
        {paths.map((file) => (
          <option key={file}>{file}</option>
        ))}
      </select>
      <PartMount
        key={path}
        name="muxsy.files/reader"
        model={{ source, target, path, revision: 0, positions }}
      />
    </section>
  );
}

function Pair({
  source,
  target,
}: {
  source: Checkout;
  target: ViewProps["target"];
}) {
  const result = useFindPaths(source, "");

  if (!result || "problem" in result) {
    return <p role="status">{result?.problem ?? "Finding files…"}</p>;
  }

  const { paths } = result.data;
  const [first, second] = paths;

  return first ? (
    <div className={styles.pair}>
      <Reader
        source={source}
        target={target}
        paths={paths}
        initial={first}
        label="First file"
      />
      <Reader
        source={source}
        target={target}
        paths={paths}
        initial={second ?? first}
        label="Second file"
      />
    </div>
  ) : (
    <p>No files found.</p>
  );
}

export function Compare({ session, target }: ViewProps) {
  const pane = {
    host: session.host,
    session: session.short_id ?? session.id,
    pane: target.pane,
  };

  const root = useRoot(pane, 0);
  const available = useViewAvailable("muxsy.files");

  if (!available) {
    return <p>Enable Files to compare two readers.</p>;
  }

  return root && "data" in root ? (
    <Pair
      key={root.data.checkout}
      source={{ ...pane, checkout: root.data.checkout }}
      target={target}
    />
  ) : (
    <p role="status">{root?.problem ?? "Reading worktree…"}</p>
  );
}

export function AskForTests({ selection, addNote }: SelectionProps) {
  return (
    <button
      type="button"
      onClick={() => addNote(`What tests cover ${selection.path}?`)}
    >
      Ask for tests
    </button>
  );
}

export const Paths: Replacement<TreeProps> = function Paths({
  Original,
  ...tree
}) {
  const [original, setOriginal] = useState(false);

  return (
    <>
      <button type="button" onClick={() => setOriginal(!original)}>
        {original ? "Show paths" : "Show original tree"}
      </button>
      {original ? (
        <Original {...tree} />
      ) : (
        <ul>
          {tree.files.map(({ path }) => (
            <li key={path}>
              <button
                type="button"
                aria-current={path === tree.active}
                onClick={() => tree.onPick(path)}
              >
                {path}
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  );
};
