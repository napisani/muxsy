import { Icon } from "../Icon/Icon.tsx";
import styles from "./ListFilter.module.css";

export function ListFilter({
  label,
  placeholder,
  query,
  onChange,
}: {
  label: string;
  placeholder: string;
  query: string;
  onChange: (query: string) => void;
}) {
  return (
    <label className={styles.filter}>
      <Icon name="search" />
      <span className="visually-hidden">{label}</span>
      <input
        type="search"
        name="filter"
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        placeholder={placeholder}
        value={query}
        onChange={(event) => onChange(event.currentTarget.value)}
      />
    </label>
  );
}
