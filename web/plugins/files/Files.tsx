import {
  FeedbackButton,
  FilePicker,
  FileSplit,
  FilterGroup,
  PartMount,
  TABLET,
  fileKeys,
  fileKinds,
  sourceHref,
  sourceStyles as styles,
  type Anchor,
  type FileKind,
  type Session,
  type ViewProps as Props,
  useAnnotationTools,
  useMediaQuery,
  useNoteCounts,
  useSourcePanel,
  useViewAvailable,
  useFindPaths,
  useKindCounts,
  useRoot,
  useSearch,
  type Checkout,
} from "@muxsy/sdk";
import { Activity, useMemo, useState } from "react";

type PickFile = (path: string, line?: number) => void;

function KindFilters({
  source,
  selected,
  change,
}: {
  source: Checkout;
  selected: readonly FileKind[];
  change: (kinds: readonly FileKind[]) => void;
}) {
  const [requested, setRequested] = useState(false);
  const result = useKindCounts(source, requested);

  const counts =
    result && "data" in result ? result.data.kind_counts : undefined;

  return (
    <details
      className={styles.filters}
      onToggle={(event) => {
        if (event.currentTarget.open) {
          setRequested(true);
        }
      }}
    >
      <summary>
        Filters{" "}
        {selected.length !== fileKinds.length ? (
          <small>(1 active)</small>
        ) : null}
      </summary>
      <div className={styles.filterBody}>
        <FilterGroup
          title="File kind"
          options={fileKinds}
          selected={selected}
          onChange={change}
          count={(kind) => counts?.[kind] ?? (result ? "—" : "…")}
        />
        {result && "problem" in result ? (
          <p className={styles.problem} role="status">
            {result.problem}
          </p>
        ) : null}
        <button
          type="button"
          className={styles.resetFilters}
          onClick={() => change(fileKinds)}
        >
          Reset filters
        </button>
      </div>
    </details>
  );
}

function Search({
  source,
  revision,
  pick,
}: {
  source: Checkout;
  revision: number;
  pick: PickFile;
}) {
  const [query, setQuery] = useState("");
  const [regex, setRegex] = useState(false);
  const [sensitive, setSensitive] = useState(false);
  const [include, setInclude] = useState("");
  const [exclude, setExclude] = useState("");

  const params = useMemo(
    () => (query ? { query, regex, sensitive, include, exclude } : null),
    [query, regex, sensitive, include, exclude],
  );

  const [stopped, setStopped] = useState<typeof params>(null);

  const result = useSearch(
    source,
    params === stopped ? null : params,
    revision,
  );

  const data = result && "data" in result ? result.data : undefined;

  const groups = useMemo(
    () => Map.groupBy(data?.matches ?? [], (hit) => hit.path),
    [data],
  );

  return (
    <>
      <label className={styles.search}>
        Search worktree
        <input
          type="search"
          value={query}
          placeholder="Find text in files"
          onChange={(event) => setQuery(event.target.value)}
        />
      </label>
      <div className={styles.selectorHead}>
        <button
          type="button"
          className={styles.filterOption}
          aria-pressed={sensitive}
          onClick={() => setSensitive(!sensitive)}
        >
          Match case
        </button>
        <button
          type="button"
          className={styles.filterOption}
          aria-pressed={regex}
          onClick={() => setRegex(!regex)}
        >
          Regex
        </button>
      </div>
      <label className={styles.search}>
        Include
        <input
          placeholder="src/**, *.go"
          value={include}
          onChange={(event) => setInclude(event.target.value)}
        />
      </label>
      <label className={styles.search}>
        Exclude
        <input
          placeholder="*_test.go"
          value={exclude}
          onChange={(event) => setExclude(event.target.value)}
        />
      </label>
      {params && !result ? (
        <div className={styles.selectorHead}>
          <span role="status">
            {params === stopped ? "Search stopped." : "Searching…"}
          </span>
          <button
            type="button"
            className={styles.filterOption}
            onClick={() => setStopped(params === stopped ? null : params)}
          >
            {params === stopped ? "Retry" : "Stop"}
          </button>
        </div>
      ) : null}
      {result && "problem" in result ? (
        <p role="status" className={styles.problem}>
          {result.problem}
        </p>
      ) : null}
      {data ? (
        <p role="status" className={styles.note}>
          {data.matches.length} matching{" "}
          {data.matches.length === 1 ? "line" : "lines"} in {groups.size}{" "}
          {groups.size === 1 ? "file" : "files"}.
          {data.truncated ? " Results limited. Narrow your search." : ""}
          {data.skipped
            ? ` Skipped ${data.skipped} unreadable, binary or large files.`
            : ""}
        </p>
      ) : null}
      <div className={styles.treeBox} onKeyDown={fileKeys}>
        {[...groups].map(([path, hits]) => (
          <details key={path} open className={styles.hits}>
            <summary title={path}>{path}</summary>
            {hits.map((hit) => (
              <button
                type="button"
                className={styles.directory}
                title={hit.text}
                key={hit.line}
                onClick={() => pick(path, hit.line)}
              >
                <strong>{hit.line}</strong> {hit.text}
              </button>
            ))}
          </details>
        ))}
      </div>
    </>
  );
}

function WorktreePicker({
  source,
  pick,
  close,
}: {
  source: Checkout;
  pick: PickFile;
  close: () => void;
}) {
  const [query, setQuery] = useState("");
  const result = useFindPaths(source, query.trim());
  const page = result && "data" in result ? result.data : undefined;

  return (
    <FilePicker
      label="Worktree file"
      query={query}
      change={setQuery}
      pick={pick}
      close={close}
      paths={page?.paths}
      more={Boolean(page?.next)}
      problem={result && "problem" in result ? result.problem : undefined}
    />
  );
}

function fileJump(anchor?: Anchor, path?: string) {
  return anchor?.kind === "file" && anchor.path === path ? anchor : undefined;
}

function useWorktree(
  session: Session,
  pane: string,
  revision: number,
  kinds: readonly FileKind[],
) {
  const host = session.host;
  const id = session.short_id ?? session.id;
  const read = useRoot({ host, session: id, pane }, revision);
  const data = read && "data" in read ? read.data : undefined;
  const checkout = data?.checkout;

  const source = useMemo(
    () => (checkout ? { host, session: id, pane, checkout } : undefined),
    [host, id, pane, checkout],
  );

  const filtered = useMemo(
    () =>
      source && kinds.length !== fileKinds.length
        ? { ...source, kinds }
        : source,
    [source, kinds],
  );

  return { read, data, source, filtered };
}

/** Beside the list, the session's own header has its name and its other views. */
function FilesHeading({
  compact,
  back,
  target,
  name,
}: {
  compact: boolean;
  back: string;
  target: Props["target"];
  name: string;
}) {
  const changes = useViewAvailable("muxsy.changes");

  return (
    <>
      {compact ? (
        <>
          <a className={styles.button} href={back}>
            Back
          </a>
          {changes ? (
            <a className={styles.button} href={sourceHref("changes", target)}>
              Changes
            </a>
          ) : null}
          <FeedbackButton compactOnly />
        </>
      ) : null}
      <div className={`${styles.title} ${styles.live}`}>
        <h1 className={compact ? undefined : "visually-hidden"}>Files</h1>
        <span>{compact ? `Live worktree · ${name}` : "Live worktree"}</span>
      </div>
    </>
  );
}

export function Files({ session, target, route, address, back, wide }: Props) {
  const tools = useAnnotationTools();
  const [revision, setRevision] = useState(0);
  const [picker, setPicker] = useState(false);
  const [search, setSearch] = useState(false);
  const [kinds, setKinds] = useState<readonly FileKind[]>(fileKinds);
  const [browse, setBrowse] = useState<Props["route"]>();
  const compact = !useMediaQuery(TABLET);

  const { read, data, source, filtered } = useWorktree(
    session,
    target.pane,
    revision,
    kinds,
  );

  const [positions] = useState(
    () => new Map<string, { page: number; top: number }>(),
  );

  const path = route.path;
  const jump = fileJump(tools?.jump, path);
  const listing = !path || browse === route;
  const filesOpen = !compact || listing;
  const notes = useNoteCounts(address, "file", source?.checkout);

  const panel = useSourcePanel(data ? () => setPicker(true) : undefined, {
    files: filesOpen,
    search,
    filtering: kinds.length !== fileKinds.length,
    fileSelected: Boolean(path),
  });

  function pick(file: string, line?: number) {
    tools?.clearJump();
    setBrowse(undefined);
    setPicker(false);
    location.hash = sourceHref("files", target, file, line);
  }

  return (
    <div {...panel.root} className={styles.review} data-files={filesOpen}>
      <header className={styles.toolbar}>
        <FilesHeading
          compact={compact}
          back={back}
          target={target}
          name={session.name}
        />
        {compact && path ? (
          <button
            type="button"
            aria-expanded={listing}
            onClick={() => setBrowse(listing ? undefined : route)}
          >
            {listing ? "Back to file" : "Browse"}
          </button>
        ) : null}
        <button
          type="button"
          className={styles.quickOpen}
          disabled={!data}
          onClick={() => setPicker(true)}
        >
          Find file…
        </button>
        <button type="button" onClick={() => setRevision(revision + 1)}>
          Refresh
        </button>
      </header>
      {!read ? (
        <p className={styles.note} role="status">
          Reading worktree…
        </p>
      ) : null}
      {read && "problem" in read ? (
        <p className={styles.problem} role="status">
          {read.problem}
        </p>
      ) : null}
      {source && filtered && data ? (
        <div key={source.checkout} className={styles.workspace}>
          <FileSplit
            label="Worktree files"
            list={panel.list}
            tree={!search}
            active={!compact}
            wide={wide}
            files={
              <>
                <div className={styles.selectorHead}>
                  <button
                    type="button"
                    className={styles.filterOption}
                    aria-pressed={!search}
                    onClick={() => setSearch(false)}
                  >
                    Files
                  </button>
                  <button
                    type="button"
                    className={styles.filterOption}
                    aria-pressed={search}
                    onClick={() => setSearch(true)}
                  >
                    Search
                  </button>
                </div>
                <KindFilters
                  source={source}
                  selected={kinds}
                  change={setKinds}
                />
                <div className={styles.explorer} hidden={search}>
                  <PartMount
                    name="muxsy.files/explorer"
                    model={{
                      source: filtered,
                      root: data,
                      active: path,
                      pick,
                      notes,
                    }}
                  />
                </div>
                <Activity mode={search ? "visible" : "hidden"}>
                  <div>
                    <Search source={filtered} revision={revision} pick={pick} />
                  </div>
                </Activity>
              </>
            }
          >
            {path ? (
              <PartMount
                key={path}
                name="muxsy.files/reader"
                model={{
                  jump,
                  target,
                  line: route.line,
                  source,
                  path,
                  revision,
                  positions,
                }}
              />
            ) : (
              <div className={styles.reader}>
                <p className={styles.note}>
                  Select a file or search the live worktree.
                </p>
              </div>
            )}
          </FileSplit>
        </div>
      ) : null}
      {picker && filtered ? (
        <WorktreePicker
          source={filtered}
          pick={pick}
          close={() => setPicker(false)}
        />
      ) : null}
    </div>
  );
}
