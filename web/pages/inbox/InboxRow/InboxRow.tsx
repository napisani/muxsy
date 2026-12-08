import { LOCAL_HOST } from "../../../api/contracts.ts";
import { href } from "../../../app/route.ts";
import { StateIcon } from "../../../components/StateIcon/StateIcon.tsx";
import { lampOf } from "../../../model/lamp.ts";
import { hostOf } from "../../../model/present.ts";
import { inboxRowName, what, type InboxRow as Row } from "../inbox.ts";
import styles from "./InboxRow.module.css";

export function InboxRow({ row, now, selected, onOpen }: { row: Row; now: number; selected: boolean; onOpen: () => void }) {
  const host = hostOf(row.agent.host);
  const said = what(row, now);
  const rowClass = [styles.row, lampOf(row.agent) === "fail" && styles.failed, selected && styles.selected].filter(Boolean).join(" ");
  return (
    <li className={rowClass}>
      <a className={styles.head} href={href("inbox", row.address)} aria-current={selected ? "true" : undefined} onClick={onOpen}>
        <StateIcon agent={row.agent} />
        <span className={styles.name}>
          <span className={styles.title}>{inboxRowName(row)}</span>
          <small>{row.agent.kind}{host !== LOCAL_HOST ? ` · ${host}` : ""}</small>
          {row.agent.attention?.pinned ? <span role="img" aria-label="pinned" title="pinned">📌</span> : null}
        </span>
        <span className={styles.age}>{said.age}</span>
        <span className={styles.what}>{said.text}</span>
      </a>
    </li>
  );
}
