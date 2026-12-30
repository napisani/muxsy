import {
  FileRow,
  GlobFilter,
  KindFilters,
  NameFilter,
  PartMount,
  changeKinds,
  emptyFilters,
  fileKeys,
  fileKinds,
  fileTree,
  isViewed,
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
  tags,
  flat,
}: {
  tags: TreeProps["tags"];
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
                tags={tags}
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
            tag={tags?.get(file.path)}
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
  tags,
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
      tags={tags}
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
  tags,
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
  tags: TreeProps["tags"];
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
      <NameFilter filters={filters} onFilter={onFilter} />
      <details className={styles.filters}>
        <summary>
          Filters {count ? <small>({count} active)</small> : null}
        </summary>
        <div className={styles.filterBody}>
          <GlobFilter filters={filters} onFilter={onFilter} />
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
          <KindFilters filters={filters} onFilter={onFilter} total={total} />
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
            model={{ files, flat, onPick, active, viewed, notes, tags }}
          />
        ) : (
          <p className={styles.note}>No matching files.</p>
        )}
      </div>
    </>
  );
}
