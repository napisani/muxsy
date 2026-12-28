import { useId, type ReactNode } from "react";
import form from "./Form.module.css";

export type FieldIds = { id: string; describedBy?: string };

// Field labels one control and says what it takes; the note describes the
// control rather than joining its name.
export function Field({
  label,
  note,
  children,
}: {
  label: string;
  note?: ReactNode;
  children: (ids: FieldIds) => ReactNode;
}) {
  const id = useId();
  const noteId = `${id}-note`;

  return (
    <div className={form.field}>
      <label htmlFor={id}>{label}</label>
      {children({ id, describedBy: note ? noteId : undefined })}
      {note ? <small id={noteId}>{note}</small> : null}
    </div>
  );
}
