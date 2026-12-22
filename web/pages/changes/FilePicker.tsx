import { useLayoutEffect, useRef, useState } from "react";
import { useFindPaths, type Checkout } from "./useFiles.ts";
import { fuzzy } from "./fileNavigation.ts";
import styles from "./ChangesPage.module.css";

export function FilePicker({ files = [], source, pick, close, label = "Changed file" }: { source?: Checkout; label?: string; files?: readonly { path: string }[]; pick: (file: string) => void; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [query, setQuery] = useState("");
  const filter = query.trim();
  const result = useFindPaths(source, filter, true);
  const page = result && "data" in result ? result.data : undefined;
  const paths = source ? page?.paths : files.filter((file) => !filter || fuzzy(file.path, filter)).map((file) => file.path);
  const first = paths?.[0];
  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();

    return () => element?.close();
  }, []);

  return <dialog ref={dialog} className={styles.filePicker} aria-label={`${label} picker`} onCancel={close}>
    <div className={styles.pickerHead}><label>Find {label.toLowerCase()} <input type="search" value={query} onChange={(event) => setQuery(event.target.value)}
      onKeyDown={(event) => {
        if (event.key === "Enter" && first) {
          event.preventDefault();
          pick(first);
        }
      }} /></label>
    <button type="button" onClick={close}>Close</button></div>
    {result && "problem" in result ? <p role="status">{result.problem}</p> : null}
    {source && !result ? <p role="status">Finding files…</p> : null}
    {paths?.length === 0 ? <p role="status">No matching files.</p> : null}
    <ul>
      {paths?.slice(0, 200).map((path) => <li key={path}><button type="button" onClick={() => pick(path)}>{path}</button></li>)}
    </ul>
    {page?.next || (paths && paths.length > 200) ? <p role="status">First 200 matches. Refine your search.</p> : null}
  </dialog>;
}
