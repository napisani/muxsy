import type { ReactNode } from "react";
import { useWide } from "../../hooks/useWide.ts";
import { Sheet } from "../Sheet/Sheet.tsx";
import styles from "./Split.module.css";

// Split puts a list beside what is open in it on a wide screen; on a narrow
// one the list fills the screen and what is open rises over it as a sheet.
export function Split({ list, detail, label, onClose }: {
  list: ReactNode;
  detail: ReactNode | null;
  label: string;
  onClose: () => void;
}) {
  const wide = useWide();
  if (!wide) {
    return (
      <>
        <div className={styles.narrow} inert={detail !== null}>{list}</div>
        {detail ? <Sheet label={label} onClose={onClose}>{detail}</Sheet> : null}
      </>
    );
  }
  return (
    <div className={styles.split}>
      <div className={styles.list}>{list}</div>
      <section className={styles.detail} aria-label={label}>{detail}</section>
    </div>
  );
}
