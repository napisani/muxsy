import { useLayoutEffect, useRef, useState } from "react";
import type { FileChange } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";

function fuzzy(path: string, query: string): boolean {
  let at = 0;
  const name = path.toLowerCase();

  for (const char of query.toLowerCase()) {
    at = name.indexOf(char, at);

    if (at === -1) {
      return false;
    }

    at++;
  }

  return true;
}

export function FilePicker({ files, pick, close }: { files: readonly FileChange[]; pick: (file: string) => void; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [query, setQuery] = useState("");
  const shown = files.filter((file) => fuzzy(file.path, query.trim()));
  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();

    return () => element?.close();
  }, []);

  return <dialog ref={dialog} className={styles.filePicker} aria-label="Changed file picker" onCancel={close}>
    <div className={styles.pickerHead}><label>Find changed file <input type="search" value={query} onChange={(event) => setQuery(event.target.value)}
      onKeyDown={(event) => {
        if (event.key === "Enter" && shown[0]) {
          event.preventDefault();
          pick(shown[0].path);
        }
      }} /></label>
    <button type="button" onClick={close}>Close</button></div>
    {!shown.length ? <p role="status">No matching files.</p> : null}
    <ul>
      {shown.map((file) => <li key={file.path}><button type="button" onClick={() => pick(file.path)}>{file.path}</button></li>)}
    </ul>
  </dialog>;
}
