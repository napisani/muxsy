import { useMemo, useState, type KeyboardEvent } from "react";
import { changeKinds, emptyFilters, fileKinds, fileTree, isViewed, type FileChange, type Filters, type Folder, type Viewed } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";

export function Delta({ adds, deletes }: { adds: number; deletes: number }) {
  return <span className={styles.delta}><span>+{adds}</span> <span>−{deletes}</span></span>;
}

function Tree({ folder, closed, onToggle, onPick, active, viewed }: { folder: Folder; closed: ReadonlySet<string>; onToggle: (path: string) => void; onPick: (path: string) => void; active?: string; viewed: Viewed }) {
  return <ul className={styles.tree}>
    {folder.folders.map((child) => {
      const open = !closed.has(child.path);
      return <li key={child.path}>
        <button type="button" className={styles.directory} aria-expanded={open} onClick={() => onToggle(child.path)}><span aria-hidden="true">{open ? "▾" : "▸"}</span> {child.name}</button>
        {open ? <Tree folder={child} closed={closed} onToggle={onToggle} onPick={onPick} active={active} viewed={viewed} /> : null}
      </li>;
    })}
    {folder.files.map((file) => (
      <li key={file.path}>
        <button type="button" className={styles.file} title={file.path} aria-current={file.path === active ? "true" : undefined} onClick={() => onPick(file.path)}>
          <span className={styles.fileName}><strong>{file.path.split("/").at(-1)}</strong><small>{file.status === "untracked" ? "Untracked" : file.change} · {file.kind}{isViewed(file, viewed) ? " · Viewed" : ""}</small></span>
          {file.deferred ? null : <Delta adds={file.adds} deletes={file.deletes} />}
        </button>
      </li>
    ))}
  </ul>;
}

function filterValues<T>(values: readonly T[], item: T): readonly T[] {
  return values.includes(item) ? values.filter((value) => value !== item) : [...values, item];
}

export function FileSelector({ files, total, active, filters, viewed, searchProblem, unsearched, onFilter, onPick }: { files: readonly FileChange[]; total: readonly FileChange[]; active?: string; filters: Filters; viewed: Viewed; searchProblem?: string; unsearched: number; onFilter: (filters: Filters) => void; onPick: (path: string) => void }) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(() => new Set());
  const folder = useMemo(() => fileTree(files), [files]);
  const count = [filters.globs, filters.contains, filters.token, filters.kinds.length !== fileKinds.length, filters.changes.length !== changeKinds.length, filters.hideViewed].filter(Boolean).length;
  const viewedCount = total.filter((file) => isViewed(file, viewed)).length;

  function toggle(path: string) {
    setClosed((dirs) => dirs.has(path) ? new Set([...dirs].filter((dir) => dir !== path)) : new Set([...dirs, path]));
  }

  function fileKeys(event: KeyboardEvent<HTMLDivElement>) {
    const down = event.key === "ArrowDown" || event.key === "j";
    const up = event.key === "ArrowUp" || event.key === "k";
    if (!down && !up) {
      return;
    }
    const rows = [...event.currentTarget.querySelectorAll("button")];
    const next = rows[rows.findIndex((row) => row === document.activeElement) + (down ? 1 : -1)];
    if (next) {
      event.preventDefault();
      next.focus();
    }
  }

  return <aside className={styles.files} aria-label="Changed files" id="changes-files">
    <div className={styles.selectorHead}><h2>Changed files</h2><small role="status">{files.length} of {total.length} · {viewedCount} viewed</small></div>
    <label className={styles.search}>File name or path<input type="search" value={filters.name} placeholder="Filter files…" onChange={(event) => onFilter({ ...filters, name: event.target.value })} /></label>
    <details className={styles.filters}>
      <summary>Filters {count ? <small>({count} active)</small> : null}</summary>
      <div className={styles.filterBody}>
        <label className={styles.search}>Path globs<input value={filters.globs} placeholder="src/**, *.md" onChange={(event) => onFilter({ ...filters, globs: event.target.value })} /></label>
        <label className={styles.search}>Contains (regex, smart case)<input value={filters.contains} aria-invalid={searchProblem !== undefined} onChange={(event) => onFilter({ ...filters, contains: event.target.value })} /></label>
        {searchProblem ? <p className={styles.problem} role="status">{searchProblem}</p> : null}
        {unsearched > 0 ? <p className={styles.note}>{unsearched} files could not be searched as text.</p> : null}
        <label className={styles.search}>Changed token<input value={filters.token} onChange={(event) => onFilter({ ...filters, token: event.target.value })} /></label>
        <fieldset><legend>File kind</legend>{fileKinds.map((kind) => <button type="button" key={kind} aria-pressed={filters.kinds.includes(kind)} onClick={() => onFilter({ ...filters, kinds: filterValues(filters.kinds, kind) })} onDoubleClick={() => onFilter({ ...filters, kinds: [kind] })}>{kind} {total.filter((file) => file.kind === kind).length}</button>)}</fieldset>
        <fieldset><legend>Change type</legend>{changeKinds.map((change) => <button type="button" key={change} aria-pressed={filters.changes.includes(change)} onClick={() => onFilter({ ...filters, changes: filterValues(filters.changes, change) })} onDoubleClick={() => onFilter({ ...filters, changes: [change] })}>{change} {total.filter((file) => file.change === change).length}</button>)}</fieldset>
        <label className={styles.check}><input type="checkbox" checked={filters.hideViewed} onChange={(event) => onFilter({ ...filters, hideViewed: event.target.checked })} />Hide viewed</label>
        <button type="button" onClick={() => onFilter(emptyFilters)}>Reset filters</button>
      </div>
    </details>
    <div className={styles.treeBox} onKeyDown={fileKeys}>
      {files.length ? <Tree folder={folder} closed={closed} onToggle={toggle} onPick={onPick} active={active} viewed={viewed} /> : <p className={styles.note}>No matching files.</p>}
    </div>
  </aside>;
}
