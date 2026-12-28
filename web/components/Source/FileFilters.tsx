import {
  changeKinds,
  fileKinds,
  type FileChange,
  type Filters,
} from "../../model/source/changeModel.ts";
import { parseGlobs } from "../../model/source/pathGlob.ts";
import { FilterGroup } from "./FilterGroup.tsx";
import styles from "./Source.module.css";

type Props = { filters: Filters; onFilter: (filters: Filters) => void };

export function NameFilter({ filters, onFilter }: Props) {
  return (
    <label className={styles.search}>
      <span className="visually-hidden">File name or path</span>
      <input
        type="search"
        value={filters.name}
        placeholder="Filter by file name or path"
        onChange={(event) => onFilter({ ...filters, name: event.target.value })}
      />
    </label>
  );
}

export function GlobFilter({ filters, onFilter }: Props) {
  const problem = parseGlobs(filters.globs).error;

  return (
    <>
      <label className={styles.search}>
        Path globs
        <input
          value={filters.globs}
          placeholder="src/**, *.md"
          aria-invalid={problem !== undefined}
          onChange={(event) =>
            onFilter({ ...filters, globs: event.target.value })
          }
        />
      </label>
      {problem ? (
        <p className={styles.problem} role="status">
          {problem}
        </p>
      ) : null}
    </>
  );
}

export function KindFilters({
  filters,
  onFilter,
  total,
}: Props & { total: readonly FileChange[] }) {
  return (
    <>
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
    </>
  );
}
