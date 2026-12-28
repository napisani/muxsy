import {
  FileRow,
  FilterGroup,
  PartMount,
  changeKinds,
  emptyFilters,
  fileKeys,
  fileKinds,
  fileTree,
  isViewed,
  parseGlobs,
  sourceStyles as styles,
  type FileChange,
  type Filters,
  type Folder,
  type TreeProps,
  type Viewed,
} from "@muxsy/sdk";
import { useEffect, useMemo, useRef, useState } from "react";

function Tree({
  folder,
  isOpen,
  onToggle,
  onPick,
  active,
  viewed,
  notes,
  flat,
}: {
  flat?: boolean;
  folder: Folder;
  isOpen: (path: string) => boolean;
  onToggle: (path: string) => void;
  onPick: (path: string) => void;
  active?: string;
  viewed: Viewed;
  notes: ReadonlyMap<string, number>;
}) {
  return (
    <ul className={styles.tree}>
      {folder.folders.map((entry) => {
        let child = entry;

        while (
          !child.files.length &&
          child.folders.length === 1 &&
          child.folders[0]
        ) {
          child = child.folders[0];
        }

        const open = isOpen(child.path);

        return (
          <li key={child.path}>
            <button
              type="button"
              className={styles.directory}
              title={child.path}
              aria-expanded={open}
              onClick={() => onToggle(child.path)}
            >
              <span aria-hidden="true">{open ? "▾" : "▸"}</span>{" "}
              {child.path.slice(folder.path ? folder.path.length + 1 : 0)}
            </button>
            {open ? (
              <Tree
                folder={child}
                isOpen={isOpen}
                onToggle={onToggle}
                onPick={onPick}
                active={active}
                viewed={viewed}
                notes={notes}
              />
            ) : null}
          </li>
        );
      })}
      {folder.files.map((file) => (
        <li key={file.path}>
          <FileRow
            flat={flat}
            file={file}
            active={file.path === active}
            viewed={isViewed(file, viewed)}
            notes={notes.get(file.path) ?? 0}
            onPick={onPick}
          />
        </li>
      ))}
    </ul>
  );
}

export function ChangedTree({
  files,
  flat,
  active,
  onPick,
  viewed,
  notes,
}: TreeProps) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(() => new Set());

  const folder = useMemo(
    () =>
      flat
        ? { name: "", path: "", files: [...files], folders: [] }
        : fileTree(files),
    [files, flat],
  );

  function toggle(path: string) {
    setClosed((dirs) =>
      dirs.has(path)
        ? new Set([...dirs].filter((dir) => dir !== path))
        : new Set([...dirs, path]),
    );
  }

  return (
    <Tree
      flat={flat}
      folder={folder}
      isOpen={(path) => !closed.has(path)}
      onToggle={toggle}
      onPick={onPick}
      active={active}
      viewed={viewed}
      notes={notes}
    />
  );
}

export function FileSelector({
  compact,
  files,
  total,
  active,
  filters,
  viewed,
  notes,
  searchProblem,
  unsearched,
  onFilter,
  onPick,
}: {
  compact: boolean;
  files: readonly FileChange[];
  total: readonly FileChange[];
  active?: string;
  filters: Filters;
  viewed: Viewed;
  notes: ReadonlyMap<string, number>;
  searchProblem?: string;
  unsearched: number;
  onFilter: (filters: Filters) => void;
  onPick: (path: string) => void;
}) {
  const [tree, setTree] = useState(false);
  const flat = compact && !tree;
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    list.current
      ?.querySelector('[aria-current="true"]')
      ?.scrollIntoView({ block: "nearest" });
  }, [active]);

  const count = [
    filters.globs,
    filters.contains,
    filters.token,
    filters.kinds.length !== fileKinds.length,
    filters.changes.length !== changeKinds.length,
    filters.hideViewed,
    filters.withAnnotations,
  ].filter(Boolean).length;

  const viewedCount = total.filter((file) => isViewed(file, viewed)).length;
  const globProblem = parseGlobs(filters.globs).error;

  return (
    <>
      <div className={styles.selectorHead}>
        <h2>Changed files</h2>
        <small role="status">
          {files.length} of {total.length} · {viewedCount} viewed
        </small>
        {compact ? (
          <button
            type="button"
            className={styles.button}
            aria-pressed={tree}
            onClick={() => setTree(!tree)}
          >
            Tree
          </button>
        ) : null}
      </div>
      <label className={styles.search}>
        <span className="visually-hidden">File name or path</span>
        <input
          type="search"
          value={filters.name}
          placeholder="Filter by file name or path"
          onChange={(event) =>
            onFilter({ ...filters, name: event.target.value })
          }
        />
      </label>
      <details className={styles.filters}>
        <summary>
          Filters {count ? <small>({count} active)</small> : null}
        </summary>
        <div className={styles.filterBody}>
          <label className={styles.search}>
            Path globs
            <input
              value={filters.globs}
              placeholder="src/**, *.md"
              aria-invalid={globProblem !== undefined}
              onChange={(event) =>
                onFilter({ ...filters, globs: event.target.value })
              }
            />
          </label>
          {globProblem ? (
            <p className={styles.problem} role="status">
              {globProblem}
            </p>
          ) : null}
          <label className={styles.search}>
            Contains (regex, smart case)
            <input
              value={filters.contains}
              aria-invalid={searchProblem !== undefined}
              onChange={(event) =>
                onFilter({ ...filters, contains: event.target.value })
              }
            />
          </label>
          {searchProblem ? (
            <p className={styles.problem} role="status">
              {searchProblem}
            </p>
          ) : null}
          {unsearched > 0 ? (
            <p className={styles.note}>
              {unsearched} files could not be searched as text.
            </p>
          ) : null}
          <label className={styles.search}>
            Changed token
            <input
              value={filters.token}
              onChange={(event) =>
                onFilter({ ...filters, token: event.target.value })
              }
            />
          </label>
          <FilterGroup
            title="File kind"
            options={fileKinds}
            selected={filters.kinds}
            count={(kind) => total.filter((file) => file.kind === kind).length}
            onChange={(kinds) => onFilter({ ...filters, kinds })}
          />
          <FilterGroup
            title="Change type"
            options={changeKinds}
            selected={filters.changes}
            count={(change) =>
              total.filter((file) => file.change === change).length
            }
            onChange={(changes) => onFilter({ ...filters, changes })}
          />
          <label className={styles.check}>
            <input
              type="checkbox"
              checked={filters.hideViewed}
              onChange={(event) =>
                onFilter({ ...filters, hideViewed: event.target.checked })
              }
            />
            Hide viewed
          </label>
          {notes.size || filters.withAnnotations ? (
            <label className={styles.check}>
              <input
                type="checkbox"
                checked={filters.withAnnotations}
                onChange={(event) =>
                  onFilter({
                    ...filters,
                    withAnnotations: event.target.checked,
                  })
                }
              />
              With annotations
            </label>
          ) : null}
          <button
            type="button"
            className={styles.resetFilters}
            onClick={() => onFilter(emptyFilters)}
          >
            Reset filters
          </button>
        </div>
      </details>
      <div ref={list} className={styles.treeBox} onKeyDown={fileKeys}>
        {files.length ? (
          <PartMount
            name="muxsy.changes/tree"
            model={{ files, flat, onPick, active, viewed, notes }}
          />
        ) : (
          <p className={styles.note}>No matching files.</p>
        )}
      </div>
    </>
  );
}
