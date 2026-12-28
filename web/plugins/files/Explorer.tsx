import {
  FileRow,
  fileKeys,
  fileKind,
  sourceStyles as styles,
  type ExplorerProps as Props,
  type FilePage,
  useMediaQuery,
  useDirectory,
  useFindPaths,
  type Checkout,
} from "@muxsy/sdk";
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from "react";

type Folder = { page?: FilePage; problem?: string; loading?: boolean };

type Row = {
  depth: number;
  path: string;
  kind: "file" | "folder" | "more" | "loading" | "retry";
  problem?: string;
};

function FolderRequest({
  source,
  path,
  offset,
  finish,
}: {
  source: Checkout;
  path: string;
  offset: number;
  finish: (path: string, result: Folder) => void;
}) {
  const result = useDirectory(source, path, offset);

  useEffect(() => {
    if (result) {
      finish(path, "data" in result ? { page: result.data } : result);
    }
  }, [path, finish, result]);

  return null;
}

function treeRows(
  folders: ReadonlyMap<string, Folder>,
  expanded: ReadonlySet<string>,
) {
  const rows: Row[] = [];
  const requests: { path: string; offset: number }[] = [];

  function append(path: string, depth: number) {
    const entry = folders.get(path);
    const page = entry?.page;

    for (const child of page?.directories ?? []) {
      rows.push({ kind: "folder", path: child, depth });

      if (expanded.has(child)) {
        append(child, depth + 1);
      }
    }

    for (const file of page?.paths ?? []) {
      rows.push({ kind: "file", path: file, depth });
    }

    if (entry?.problem) {
      rows.push({ kind: "retry", path, depth, problem: entry.problem });
    } else if (!page || entry?.loading) {
      rows.push({ kind: "loading", path, depth });
      requests.push({ path, offset: page?.next ?? 0 });
    } else if (page.next) {
      rows.push({ kind: "more", path, depth });
    }
  }

  append("", 0);

  return { rows, requests };
}

function useTree(root: FilePage, kinds: Checkout["kinds"], active?: string) {
  const [previousKinds, setPreviousKinds] = useState(kinds);

  const [folders, setFolders] = useState(
    () => new Map<string, Folder>(kinds ? [] : [["", { page: root }]]),
  );

  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [previous, setPrevious] = useState<string>();

  if (kinds !== previousKinds) {
    setPreviousKinds(kinds);
    setFolders(new Map(kinds ? [] : [["", { page: root }]]));
  }

  if (previous !== active) {
    const parents = active?.split("/").slice(0, -1) ?? [];

    setPrevious(active);
    setExpanded(
      new Set([
        ...expanded,
        ...parents.map((_, i) => parents.slice(0, i + 1).join("/")),
      ]),
    );
  }

  const finish = useCallback((path: string, result: Folder) => {
    setFolders((current) => {
      const prior = current.get(path)?.page;
      const incoming = result.page;

      const page =
        incoming && prior
          ? {
              ...incoming,
              paths: [...new Set([...prior.paths, ...incoming.paths])],
              directories: [
                ...new Set([
                  ...(prior.directories ?? []),
                  ...(incoming.directories ?? []),
                ]),
              ],
            }
          : (incoming ?? prior);

      return new Map(current).set(path, { ...result, page });
    });
  }, []);

  function toggle(row: Row) {
    if (row.kind !== "folder") {
      finish(row.path, { loading: true });

      return;
    }

    const next = new Set(expanded);

    if (!next.delete(row.path)) {
      next.add(row.path);
    }

    setExpanded(next);
  }

  const tree = useMemo(() => treeRows(folders, expanded), [folders, expanded]);

  return { ...tree, expanded, finish, toggle };
}

function WindowedTree({
  tree,
  active,
  pick,
  notes,
}: Pick<Props, "active" | "pick" | "notes"> & {
  tree: ReturnType<typeof useTree>;
}) {
  const { rows, expanded, toggle } = tree;
  const box = useRef<HTMLDivElement>(null);
  const height = useMediaQuery("(pointer: coarse), (width < 50rem)") ? 44 : 26;
  const [viewport, setViewport] = useState({ top: 0, size: 0 });
  const start = Math.max(0, Math.floor(viewport.top / height) - 8);
  const end = Math.ceil((viewport.top + viewport.size) / height) + 8;

  const selected = useMemo(
    () => rows.findIndex((row) => row.kind === "file" && row.path === active),
    [rows, active],
  );

  useLayoutEffect(() => {
    const node = box.current;

    if (!node) {
      return;
    }

    function measure() {
      if (node && node.clientHeight) {
        setViewport({ top: node.scrollTop, size: node.clientHeight });
      }
    }

    const observer = new ResizeObserver(measure);

    observer.observe(node);
    measure();

    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    const node = box.current;

    if (
      node &&
      selected >= 0 &&
      node.clientHeight &&
      (selected * height < node.scrollTop ||
        (selected + 1) * height > node.scrollTop + node.clientHeight)
    ) {
      node.scrollTop = Math.max(0, selected * height - node.clientHeight / 2);
    }
  }, [height, selected]);

  function navigate(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key !== "Home" && event.key !== "End") {
      fileKeys(event);

      return;
    }

    event.preventDefault();
    const node = event.currentTarget;
    const last = event.key === "End";

    node.scrollTop = last ? node.scrollHeight : 0;
    setViewport({ top: node.scrollTop, size: node.clientHeight });
    requestAnimationFrame(() =>
      [...node.querySelectorAll("button")].at(last ? -1 : 0)?.focus(),
    );
  }

  return (
    <div
      className={styles.virtualTree}
      ref={box}
      onKeyDown={navigate}
      onScroll={({ currentTarget }) =>
        setViewport({
          top: currentTarget.scrollTop,
          size: currentTarget.clientHeight,
        })
      }
    >
      {!rows.length ? (
        <p role="status" className={styles.note}>
          No matching files.
        </p>
      ) : null}
      <ul
        className={styles.tree}
        style={{ height: rows.length * height, paddingTop: start * height }}
      >
        {rows.slice(start, end).map((row, index) => {
          const open = expanded.has(row.path);
          const name = row.path.split("/").at(-1);

          return (
            <li
              key={row.kind + ":" + row.path}
              aria-setsize={rows.length}
              aria-posinset={start + index + 1}
              style={{
                height,
                paddingInlineStart: Math.min(row.depth, 12) * 8,
              }}
            >
              {row.kind === "file" ? (
                <FileRow
                  file={{ path: row.path, kind: fileKind(row.path) }}
                  active={active === row.path}
                  viewed={false}
                  notes={notes.get(row.path) ?? 0}
                  onPick={pick}
                />
              ) : null}
              {row.kind === "folder" ? (
                <button
                  type="button"
                  className={styles.directory}
                  title={row.path}
                  aria-expanded={open}
                  onClick={() => toggle(row)}
                >
                  <span aria-hidden="true">{open ? "▾" : "▸"}</span> {name}
                </button>
              ) : null}
              {row.kind === "loading" ? (
                <span role="status" className={styles.note}>
                  Loading…
                </span>
              ) : null}
              {row.kind === "more" || row.kind === "retry" ? (
                <button
                  type="button"
                  className={styles.directory}
                  title={row.problem}
                  onClick={() => toggle(row)}
                >
                  {row.problem ? "Retry: " + row.problem : "Load more…"}
                </button>
              ) : null}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

export function Explorer({ source, root, active, pick, notes }: Props) {
  const [filter, setFilter] = useState("");
  const query = filter.trim();
  const result = useFindPaths(source, query || null);
  const page = result && "data" in result ? result.data : undefined;
  const tree = useTree(root, source.kinds, active);

  return (
    <>
      <label className={styles.search}>
        Find file
        <input
          type="search"
          value={filter}
          placeholder="File name or path"
          onChange={(event) => setFilter(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter" && page?.paths[0]) {
              pick(page.paths[0]);
            }
          }}
        />
      </label>
      {tree.requests.slice(0, 4).map(({ path, offset }) => (
        <FolderRequest
          key={path}
          source={source}
          path={path}
          offset={offset}
          finish={tree.finish}
        />
      ))}
      {query ? (
        <div className={styles.treeBox} onKeyDown={fileKeys}>
          {!result ? <p role="status">Finding files…</p> : null}
          {result && "problem" in result ? (
            <p role="status" className={styles.problem}>
              {result.problem}
            </p>
          ) : null}
          {page?.paths.map((path) => (
            <FileRow
              key={path}
              flat
              file={{ path, kind: fileKind(path) }}
              active={active === path}
              viewed={false}
              notes={notes.get(path) ?? 0}
              onPick={pick}
            />
          ))}
          {page && !page.paths.length ? (
            <p role="status">No matching files.</p>
          ) : null}
          {page?.next ? (
            <p role="status">First 200 matches. Refine your search.</p>
          ) : null}
        </div>
      ) : (
        <WindowedTree tree={tree} active={active} pick={pick} notes={notes} />
      )}
    </>
  );
}
