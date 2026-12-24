import { LOCAL_HOST } from "../../../api/contracts.ts";
import { href } from "../../../app/route.ts";
import { Icon } from "../../../components/Icon/Icon.tsx";
import { AgentGlyph, StateIcon } from "../../../components/StateIcon/StateIcon.tsx";
import { Attention, lampOf } from "../../../model/lamp.ts";
import { PrMarks } from "../../sessions/PrMarks/PrMarks.tsx";
import { hostOf, projectBranch } from "../../../model/present.ts";
import { inboxRowName, what, type InboxRow as Row } from "../inbox.ts";
import styles from "./InboxRow.module.css";

export function InboxRow({ row, now, selected, onOpen }: { row: Row; now: number; selected: boolean; onOpen: () => void }) {
  const host = hostOf(row.agent.host);
  const said = what(row, now);
  const name = inboxRowName(row);
  const pr = row.session?.metadata.pull_request;

  const detail = [
    row.section === Attention.needsYou || row.section === Attention.snoozed ? said.text : undefined,
    host !== LOCAL_HOST ? host : undefined,
    row.session && projectBranch(row.session),
  ].filter(Boolean).join(" · ");

  const rowClass = [styles.row, lampOf(row.agent) === "fail" && styles.failed, selected && styles.selected].filter(Boolean).join(" ");

  return (
    <li className={rowClass}>
      <a className={styles.head} href={href("inbox", row.address)} aria-current={selected ? "true" : undefined} onClick={onOpen}>
        <StateIcon agent={row.agent} />
        <span className={styles.name}>
          <AgentGlyph kind={row.agent.kind} />
          <span title={name}>{name}</span>
          {row.agent.attention?.pinned ? <Icon name="pin" label="pinned" size="sm" /> : null}
        </span>
        <span className={styles.age}>
          {pr?.found && pr.number ? <PrMarks pr={pr} /> : null}
          {said.age}
        </span>
        {detail ? <span className={styles.what} title={detail}>{detail}</span> : null}
      </a>
    </li>
  );
}
