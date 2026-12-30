import { LOCAL_HOST } from "../../api/contracts.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { ListRow } from "../../components/ListRow/ListRow.tsx";
import {
  AgentGlyph,
  StateIcon,
} from "../../components/StateIcon/StateIcon.tsx";
import { Attention, lampOf } from "../../model/lamp.ts";
import { hostOf, projectBranch } from "../../model/present.ts";
import { inboxRowName, PINNED, what, type InboxRow as Row } from "./inbox.ts";

// The other sections' names, with the lamp, say what their agents are doing.
const spoken = new Set<string>([PINNED, Attention.snoozed]);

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
  const failed = lampOf(row.agent) === "fail";

  const detail = [
    spoken.has(row.section) || failed ? said.text : undefined,
    host !== LOCAL_HOST ? host : undefined,
    row.session && projectBranch(row.session),
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <ListRow
      href={to}
      selected={selected}
      failed={failed}
      onOpen={onOpen}
      icon={<StateIcon agent={row.agent} />}
      glyphs={<AgentGlyph kind={row.agent.kind} />}
      name={inboxRowName(row)}
      after={
        row.agent.attention?.pinned ? (
          <Icon name="pin" label="pinned" size="sm" />
        ) : null
      }
      review={row.session?.metadata.review}
      age={said.age}
      detail={detail}
    />
  );
}
