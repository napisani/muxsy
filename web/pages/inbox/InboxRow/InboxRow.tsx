import { LOCAL_HOST } from "../../../api/contracts.ts";
import { href } from "../../../app/route.ts";
import { Icon } from "../../../components/Icon/Icon.tsx";
import { StateIcon } from "../../../components/StateIcon/StateIcon.tsx";
import { lampOf } from "../../../model/lamp.ts";
import { hostOf } from "../../../model/present.ts";
import { inboxRowName, what, type InboxRow as Row } from "../inbox.ts";
import styles from "./InboxRow.module.css";

export function InboxRow({ row, now, selected, onOpen }: { row: Row; now: number; selected: boolean; onOpen: () => void }) {
  const host = hostOf(row.agent.host);
  const said = what(row, now);
  const name = inboxRowName(row);
  const rowClass = [styles.row, lampOf(row.agent) === "fail" && styles.failed, selected && styles.selected].filter(Boolean).join(" ");

  return (
    <li className={rowClass}>
      <a className={styles.head} href={href("inbox", row.address)} aria-current={selected ? "true" : undefined} onClick={onOpen}>
        <StateIcon agent={row.agent} />
        <span className={styles.name}>
          <span title={name}>{name}</span>
          {row.agent.attention?.pinned ? <Icon name="pin" label="pinned" size="sm" /> : null}
        </span>
        <span className={styles.what}>
          {row.agent.kind}{host !== LOCAL_HOST ? ` · ${host}` : ""} · {said.text}
        </span>
        <span className={styles.age}>{said.age}</span>
      </a>
    </li>
  );
}
