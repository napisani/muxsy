import {
  FileRow,
  GlobFilter,
  KindFilters,
  NameFilter,
  emptyFilters,
  fileKeys,
  isViewed,
  sourceStyles,
  type FileChange,
  type Filters,
  type Viewed,
} from "@muxsy/sdk";
import styles from "./shell.module.css";
import { stepsOn, type Walkthrough } from "./walkthrough.ts";

function StepButton({
  index,
  title,
  current,
  done,
  hidden,
  onPick,
}: {
  index: number;
  title: string;
  current: boolean;
  done?: boolean;
  hidden?: boolean;
  onPick: (step: number) => void;
}) {
  return (
    <li>
      <button
        type="button"
        className={styles.step}
        aria-current={current ? "step" : undefined}
        data-hidden={hidden}
        onClick={() => onPick(index)}
      >
        <span className={styles.number} data-done={done}>
          {done ? (
            <span aria-label={`Step ${index}, reviewed`}>✓</span>
          ) : (
            index || "·"
          )}
        </span>
        <span>{title}</span>
      </button>
    </li>
  );
}

function Steps({
  tour,
  step,
  done,
  hidden,
  onPick,
}: {
  tour: Walkthrough;
  step: number;
  done: readonly number[];
  hidden: ReadonlySet<string>;
  onPick: (step: number) => void;
}) {
  const entries = tour.steps.map((entry, index) => ({
    ...entry,
    index: index + 1,
  }));

  const list = (supporting: boolean) =>
    entries
      .filter((entry) => Boolean(entry.supporting) === supporting)
      .map(({ index, title, notes }) => (
        <StepButton
          key={index}
          index={index}
          title={title}
          current={index === step}
          done={done.includes(index)}
          onPick={onPick}
          hidden={notes.every(({ path }) => hidden.has(path))}
        />
      ));

  const support = list(true);

  return (
    <nav aria-label="Steps">
      <ol>
        <StepButton
          index={0}
          title="Overview"
          current={step === 0}
          onPick={onPick}
        />
      </ol>
      <h3>Core changes</h3>
      <ol>{list(false)}</ol>
      {support.length ? (
        <>
          <h3>Supporting changes</h3>
          <ol>{support}</ol>
        </>
      ) : null}
    </nav>
  );
}

type FilesProps = {
  tour: Walkthrough;
  files: readonly FileChange[];
  total: readonly FileChange[];
  active?: string;
  viewed: Viewed;
  notes: ReadonlyMap<string, number>;
  filters: Filters;
  onFilter: (filters: Filters) => void;
  onPick: (path: string) => void;
};

function folders(files: readonly FileChange[]) {
  const groups = new Map<string, FileChange[]>();

  for (const file of files) {
    const folder = file.path.slice(0, Math.max(0, file.path.lastIndexOf("/")));
    const group = groups.get(folder);

    if (group) {
      group.push(file);
    } else {
      groups.set(folder, [file]);
    }
  }

  return [...groups];
}

function Files({
  tour,
  files,
  total,
  active,
  viewed,
  notes,
  filters,
  onFilter,
  onPick,
}: FilesProps) {
  return (
    <section aria-label="Changed files">
      <div className={styles.filesHead}>
        <h3>Changed files</h3>
        <small role="status">
          {files.length} of {total.length}
        </small>
      </div>
      <NameFilter filters={filters} onFilter={onFilter} />
      <details className={sourceStyles.filters}>
        <summary>Filters</summary>
        <div className={sourceStyles.filterBody}>
          <GlobFilter filters={filters} onFilter={onFilter} />
          <KindFilters filters={filters} onFilter={onFilter} total={total} />
          <label className={sourceStyles.check}>
            <input
              type="checkbox"
              checked={filters.hideViewed}
              onChange={(event) =>
                onFilter({ ...filters, hideViewed: event.target.checked })
              }
            />
            Hide reviewed
          </label>
          <button
            type="button"
            className={sourceStyles.resetFilters}
            onClick={() => onFilter(emptyFilters)}
          >
            Reset filters
          </button>
        </div>
      </details>
      <div className={sourceStyles.treeBox} onKeyDown={fileKeys}>
        {folders(files).map(([folder, entries]) => (
          <div key={folder}>
            {folder ? <p className={styles.folder}>{folder}</p> : null}
            <ul className={sourceStyles.tree}>
              {entries.map((file) => {
                const steps = stepsOn(tour.steps, file.path);

                return (
                  <li key={file.path} className={styles.file}>
                    <FileRow
                      file={file}
                      active={file.path === active}
                      viewed={isViewed(file, viewed)}
                      notes={notes.get(file.path) ?? 0}
                      onPick={onPick}
                    />
                    <span
                      className={styles.fileSteps}
                      title={
                        steps.length
                          ? `In step ${steps.join(", ")}`
                          : "Not in the walkthrough"
                      }
                    >
                      {steps.join(" ")}
                    </span>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
        {files.length ? null : (
          <p className={sourceStyles.note}>No matching files.</p>
        )}
      </div>
    </section>
  );
}

export function Sidebar({
  step,
  done,
  onStep,
  hidden,
  ...files
}: FilesProps & {
  step: number;
  hidden: ReadonlySet<string>;
  done: readonly number[];
  onStep: (step: number) => void;
}) {
  return (
    <>
      <Steps
        tour={files.tour}
        step={step}
        done={done}
        hidden={hidden}
        onPick={onStep}
      />
      <Files {...files} />
    </>
  );
}
