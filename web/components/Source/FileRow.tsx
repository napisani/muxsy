import { Icon, type IconName } from "../Icon/Icon.tsx";
import type { FileTag } from "../../extensions/contracts.ts";
import type { FileChange, FileKind } from "../../model/source/changeModel.ts";
import styles from "./Source.module.css";

export function Delta({ adds, deletes }: { adds: number; deletes: number }) {
  return (
    <span className={styles.delta}>
      <span data-zero={adds === 0}>+{adds}</span>{" "}
      <span data-zero={deletes === 0}>−{deletes}</span>
    </span>
  );
}

const changeMarks = {
  modified: "~",
  added: "+",
  deleted: "−",
  untracked: "?",
} satisfies Record<FileChange["status"], string>;

const kindIcons = {
  Implementation: "code",
  Tests: "flask",
  Docs: "document",
  Config: "sliders",
} satisfies Record<FileKind, IconName>;

type Entry = Pick<FileChange, "path" | "kind"> | FileChange;

function changeDetails(file?: FileChange) {
  if (!file) {
    return { counts: "" };
  }

  const change = file.status === "untracked" ? "Untracked" : file.change;

  const status = file.previous_path
    ? `Renamed from ${file.previous_path}`
    : change;

  const counts = file.deferred
    ? ""
    : `, ${file.adds} added, ${file.deletes} removed`;

  return {
    status,
    counts,
    mark: file.previous_path ? "→" : changeMarks[file.status],
  };
}

export function FileRow({
  file,
  active,
  viewed,
  notes,
  onPick,
  flat,
  tag,
}: {
  tag?: FileTag;
  flat?: boolean;
  file: Entry;
  active: boolean;
  viewed: boolean;
  notes: number;
  onPick: (path: string) => void;
}) {
  const diff = "status" in file ? file : undefined;
  const { status, counts, mark } = changeDetails(diff);
  const noteLabel = `${notes} draft annotation${notes === 1 ? "" : "s"}`;
  const label = `${file.path}, ${status ? `${status}, ` : ""}${file.kind}${viewed ? ", Viewed" : ""}${counts}${notes ? `, ${noteLabel}` : ""}${tag ? `, ${tag.label}` : ""}`;

  return (
    <button
      type="button"
      className={styles.file}
      title={file.path}
      aria-label={label}
      aria-current={active ? "true" : undefined}
      onClick={() => onPick(file.path)}
    >
      <span
        className={styles.fileMark}
        data-status={diff?.status}
        title={status}
        aria-hidden="true"
      >
        {mark}
      </span>
      <span className={styles.fileKind} title={file.kind} aria-hidden="true">
        <Icon name={kindIcons[file.kind]} size="sm" />
      </span>
      <span className={styles.fileLabel}>
        <span className={styles.fileName}>{file.path.split("/").at(-1)}</span>
        {flat && file.path.includes("/") ? (
          <small>{file.path.slice(0, file.path.lastIndexOf("/"))}</small>
        ) : null}
      </span>
      <span className={styles.fileExtras} aria-hidden="true">
        {notes ? (
          <span className={styles.fileNotes} title={noteLabel}>
            {notes}
          </span>
        ) : null}
        {viewed ? (
          <span className={styles.fileViewed} title="Viewed">
            <Icon name="check" size="sm" />
          </span>
        ) : null}
        {diff && !diff.deferred ? (
          <Delta adds={diff.adds} deletes={diff.deletes} />
        ) : null}
        {tag ? (
          <span className={styles.fileTag} title={tag.label}>
            {tag.text}
          </span>
        ) : null}
      </span>
    </button>
  );
}
