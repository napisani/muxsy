import { useLayoutEffect, useRef } from "react";
import styles from "./Source.module.css";

export function FilePicker({
  label,
  pick,
  close,
  query,
  change,
  paths,
  more,
  problem,
}: {
  label: string;
  pick: (file: string) => void;
  close: () => void;
  query: string;
  change: (query: string) => void;
  paths?: readonly string[];
  more?: boolean;
  problem?: string;
}) {
  const dialog = useRef<HTMLDialogElement>(null);

  const first = paths?.[0];
  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();

    return () => element?.close();
  }, []);

  return (
    <dialog
      ref={dialog}
      className={styles.filePicker}
      aria-label={`${label} picker`}
      onCancel={close}
    >
      <div className={styles.pickerHead}>
        <label>
          Find {label.toLowerCase()}{" "}
          <input
            type="search"
            value={query}
            onChange={(event) => change(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && first) {
                event.preventDefault();
                pick(first);
              }
            }}
          />
        </label>
        <button type="button" onClick={close}>
          Close
        </button>
      </div>
      {problem ? <p role="status">{problem}</p> : null}
      {!problem && !paths ? <p role="status">Finding files…</p> : null}
      {paths?.length === 0 ? <p role="status">No matching files.</p> : null}
      <ul>
        {paths?.slice(0, 200).map((path) => (
          <li key={path}>
            <button type="button" onClick={() => pick(path)}>
              {path}
            </button>
          </li>
        ))}
      </ul>
      {more || (paths && paths.length > 200) ? (
        <p role="status">First 200 matches. Refine your search.</p>
      ) : null}
    </dialog>
  );
}
