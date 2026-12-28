import styles from "./Source.module.css";

function filterValues<T>(values: readonly T[], item: T): readonly T[] {
  return values.includes(item)
    ? values.filter((value) => value !== item)
    : [...values, item];
}

export function FilterGroup<T extends string>({
  title,
  options,
  selected,
  count,
  onChange,
}: {
  title: string;
  options: readonly T[];
  selected: readonly T[];
  count: (item: T) => number | string;
  onChange: (selection: readonly T[]) => void;
}) {
  return (
    <fieldset>
      <legend>{title}</legend>
      {options.map((item) => {
        const included = selected.includes(item);

        return (
          <button
            type="button"
            key={item}
            className={styles.filterOption}
            aria-pressed={included}
            onClick={() => onChange(filterValues(selected, item))}
            onDoubleClick={() => onChange([item])}
          >
            <span className={styles.filterMark} aria-hidden="true">
              {included ? "✓" : ""}
            </span>
            {item} <small>{count(item)}</small>
          </button>
        );
      })}
    </fieldset>
  );
}
