import { useMemo, useState } from "react";
import { Icon, type IconName } from "../../components/Icon/Icon.tsx";
import { changeKinds, emptyFilters, fileKinds, fileTree, isViewed, type FileChange, type FileKind, type Filters, type Folder, type Viewed } from "./changeModel.ts";
import { fileKeys } from "./fileNavigation.ts";
import { parseGlobs } from "./pathGlob.ts";
import styles from "./ChangesPage.module.css";

export function Delta({ adds, deletes }: { adds: number; deletes: number }) {
  return <span className={styles.delta}><span data-zero={adds === 0}>+{adds}</span> <span data-zero={deletes === 0}>−{deletes}</span></span>;
}

const changeMarks = { modified: "~", added: "+", deleted: "−", untracked: "?" } satisfies Record<FileChange["status"], string>;
const kindIcons = { Implementation: "code", Tests: "flask", Docs: "document", Config: "sliders" } satisfies Record<FileKind, IconName>;

type Entry = Pick<FileChange, "path" | "kind"> | FileChange;

function changeDetails(file?: FileChange) {
  if (!file) {
    return { counts: "" };
  }

  const change = file.status === "untracked" ? "Untracked" : file.change;
  const status = file.previous_path ? `Renamed from ${file.previous_path}` : change;
  const counts = file.deferred ? "" : `, ${file.adds} added, ${file.deletes} removed`;

  return { status, counts, mark: file.previous_path ? "→" : changeMarks[file.status] };
}

export function FileRow({ file, active, viewed, notes, onPick, flat }: { flat?: boolean; file: Entry; active: boolean; viewed: boolean; notes: number; onPick: (path: string) => void }) {
  const diff = "status" in file ? file : undefined;
  const { status, counts, mark } = changeDetails(diff);
  const noteLabel = `${notes} draft annotation${notes === 1 ? "" : "s"}`;
  const label = `${file.path}, ${status ? `${status}, ` : ""}${file.kind}${viewed ? ", Viewed" : ""}${counts}${notes ? `, ${noteLabel}` : ""}`;

  return <button type="button" className={styles.file} title={file.path} aria-label={label}
    aria-current={active ? "true" : undefined} onClick={() => onPick(file.path)}>
    <span className={styles.fileMark} data-status={diff?.status} title={status} aria-hidden="true">{mark}</span>
    <span className={styles.fileKind} title={file.kind} aria-hidden="true"><Icon name={kindIcons[file.kind]} size="sm" /></span>
    <span className={styles.fileLabel}>
      <span className={styles.fileName}>{file.path.split("/").at(-1)}</span>
      {flat && file.path.includes("/") ? <small>{file.path.slice(0, file.path.lastIndexOf("/"))}</small> : null}
    </span>
    <span className={styles.fileExtras} aria-hidden="true">
      {notes ? <span className={styles.fileNotes} title={noteLabel}>{notes}</span> : null}
      {viewed ? <span className={styles.fileViewed} title="Viewed"><Icon name="check" size="sm" /></span> : null}
      {diff && !diff.deferred ? <Delta adds={diff.adds} deletes={diff.deletes} /> : null}
    </span>
  </button>;
}

function Tree({ folder, isOpen, onToggle, onPick, active, viewed, notes, flat }: { flat?: boolean; folder: Folder; isOpen: (path: string) => boolean; onToggle: (path: string) => void; onPick: (path: string) => void; active?: string; viewed: Viewed; notes: ReadonlyMap<string, number> }) {
  return <ul className={styles.tree}>
    {folder.folders.map((entry) => {
      let child = entry;

      while (!child.files.length && child.folders.length === 1 && child.folders[0]) {
        child = child.folders[0];
      }

      const open = isOpen(child.path);

      return <li key={child.path}>
        <button type="button" className={styles.directory} title={child.path} aria-expanded={open} onClick={() => onToggle(child.path)}><span aria-hidden="true">{open ? "▾" : "▸"}</span> {child.path.slice(folder.path ? folder.path.length + 1 : 0)}</button>
        {open ? <Tree folder={child} isOpen={isOpen} onToggle={onToggle} onPick={onPick} active={active} viewed={viewed} notes={notes} /> : null}
      </li>;
    })}
    {folder.files.map((file) => (
      <li key={file.path}>
        <FileRow flat={flat} file={file} active={file.path === active} viewed={isViewed(file, viewed)} notes={notes.get(file.path) ?? 0} onPick={onPick} />
      </li>
    ))}
  </ul>;
}

function filterValues<T>(values: readonly T[], item: T): readonly T[] {
  return values.includes(item) ? values.filter((value) => value !== item) : [...values, item];
}

export function FilterGroup<T extends string>({ title, options, selected, count, onChange }: {
  title: string;
  options: readonly T[];
  selected: readonly T[];
  count: (item: T) => number | string;
  onChange: (selection: readonly T[]) => void;
}) {
  return <fieldset><legend>{title}</legend>{options.map((item) => {
    const included = selected.includes(item);

    return <button type="button" key={item} className={styles.filterOption} aria-pressed={included}
      onClick={() => onChange(filterValues(selected, item))} onDoubleClick={() => onChange([item])}>
      <span className={styles.filterMark} aria-hidden="true">{included ? "✓" : ""}</span>
      {item} <small>{count(item)}</small>
    </button>;
  })}</fieldset>;
}

export function FileSelector({ compact, files, total, active, filters, viewed, notes, searchProblem, unsearched, onFilter, onPick }: { compact: boolean; files: readonly FileChange[]; total: readonly FileChange[]; active?: string; filters: Filters; viewed: Viewed; notes: ReadonlyMap<string, number>; searchProblem?: string; unsearched: number; onFilter: (filters: Filters) => void; onPick: (path: string) => void }) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(() => new Set());
  const [tree, setTree] = useState(false);
  const flat = compact && !tree;
  const folder = useMemo(() => flat ? { name: "", path: "", files: [...files], folders: [] } : fileTree(files), [files, flat]);
  const count = [filters.globs, filters.contains, filters.token, filters.kinds.length !== fileKinds.length, filters.changes.length !== changeKinds.length, filters.hideViewed, filters.withAnnotations].filter(Boolean).length;
  const viewedCount = total.filter((file) => isViewed(file, viewed)).length;
  const globProblem = parseGlobs(filters.globs).error;

  function toggle(path: string) {
    setClosed((dirs) => dirs.has(path) ? new Set([...dirs].filter((dir) => dir !== path)) : new Set([...dirs, path]));
  }

  return <aside className={styles.files} aria-label="Changed files" id="changes-files">
    <div className={styles.selectorHead}><h2>Changed files</h2><small role="status">{files.length} of {total.length} · {viewedCount} viewed</small>
      {compact ? <button type="button" className={styles.button} aria-pressed={tree} onClick={() => setTree(!tree)}>Tree</button> : null}
    </div>
    <label className={styles.search}><span className="visually-hidden">File name or path</span><input type="search" value={filters.name} placeholder="Filter by file name or path" onChange={(event) => onFilter({ ...filters, name: event.target.value })} /></label>
    <details className={styles.filters}>
      <summary>Filters {count ? <small>({count} active)</small> : null}</summary>
      <div className={styles.filterBody}>
        <label className={styles.search}>Path globs<input value={filters.globs} placeholder="src/**, *.md" aria-invalid={globProblem !== undefined} onChange={(event) => onFilter({ ...filters, globs: event.target.value })} /></label>
        {globProblem ? <p className={styles.problem} role="status">{globProblem}</p> : null}
        <label className={styles.search}>Contains (regex, smart case)<input value={filters.contains} aria-invalid={searchProblem !== undefined} onChange={(event) => onFilter({ ...filters, contains: event.target.value })} /></label>
        {searchProblem ? <p className={styles.problem} role="status">{searchProblem}</p> : null}
        {unsearched > 0 ? <p className={styles.note}>{unsearched} files could not be searched as text.</p> : null}
        <label className={styles.search}>Changed token<input value={filters.token} onChange={(event) => onFilter({ ...filters, token: event.target.value })} /></label>
        <FilterGroup title="File kind" options={fileKinds} selected={filters.kinds}
          count={(kind) => total.filter((file) => file.kind === kind).length} onChange={(kinds) => onFilter({ ...filters, kinds })} />
        <FilterGroup title="Change type" options={changeKinds} selected={filters.changes}
          count={(change) => total.filter((file) => file.change === change).length} onChange={(changes) => onFilter({ ...filters, changes })} />
        <label className={styles.check}><input type="checkbox" checked={filters.hideViewed} onChange={(event) => onFilter({ ...filters, hideViewed: event.target.checked })} />Hide viewed</label>
        {notes.size || filters.withAnnotations ? <label className={styles.check}><input type="checkbox" checked={filters.withAnnotations} onChange={(event) => onFilter({ ...filters, withAnnotations: event.target.checked })} />With annotations</label> : null}
        <button type="button" className={styles.resetFilters} onClick={() => onFilter(emptyFilters)}>Reset filters</button>
      </div>
    </details>
    <div className={styles.treeBox} onKeyDown={fileKeys}>
      {files.length ? <Tree flat={flat} folder={folder} isOpen={(path) => !closed.has(path)} onToggle={toggle} onPick={onPick} active={active} viewed={viewed} notes={notes} /> : <p className={styles.note}>No matching files.</p>}
    </div>
  </aside>;
}
