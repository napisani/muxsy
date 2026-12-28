import { LOCAL_HOST } from "../../api/contracts.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { ListRow } from "../../components/ListRow/ListRow.tsx";
import {
  AgentGlyph,
  StateIcon,
} from "../../components/StateIcon/StateIcon.tsx";
import { Attention, lampOf } from "../../model/lamp.ts";
import { hostOf, projectBranch } from "../../model/present.ts";
import { inboxRowName, what, type InboxRow as Row } from "./inbox.ts";

export function InboxRow({
  row,
  to,
  now,
  selected,
  onOpen,
}: {
  row: Row;
  to: string;
  now: number;
  selected: boolean;
  onOpen: () => void;
}) {
  const host = hostOf(row.agent.host);
  const said = what(row, now);

  const detail = [
    row.section === Attention.needsYou || row.section === Attention.snoozed
      ? said.text
      : undefined,
    host !== LOCAL_HOST ? host : undefined,
    row.session && projectBranch(row.session),
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <ListRow
      href={to}
      selected={selected}
      failed={lampOf(row.agent) === "fail"}
      onOpen={onOpen}
      icon={<StateIcon agent={row.agent} />}
      glyphs={<AgentGlyph kind={row.agent.kind} />}
      name={inboxRowName(row)}
      after={
        row.agent.attention?.pinned ? (
          <Icon name="pin" label="pinned" size="sm" />
        ) : null
      }
      pr={row.session?.metadata.pull_request}
      age={said.age}
      detail={detail}
    />
  );
}
