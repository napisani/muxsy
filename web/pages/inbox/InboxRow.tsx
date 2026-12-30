import { RowActions, RowMarks } from "../../extensions/Mount.tsx";
import { LOCAL_HOST } from "../../api/contracts.ts";
import { close } from "../../app/route.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { ListRow } from "../../components/ListRow/ListRow.tsx";
import {
  AgentGlyph,
  StateIcon,
} from "../../components/StateIcon/StateIcon.tsx";
import { Attention, lampOf } from "../../model/lamp.ts";
import { hostOf, projectBranch } from "../../model/present.ts";
import {
  AgentActions,
  SessionActions,
} from "../sessions/SessionPanel/SessionActions.tsx";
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
  const name = inboxRowName(row);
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
      session={row.session}
      agent={row.agent}
      href={to}
      selected={selected}
      failed={failed}
      onOpen={onOpen}
      icon={<StateIcon agent={row.agent} />}
      glyphs={<AgentGlyph kind={row.agent.kind} />}
      name={name}
      after={
        <>
          {row.agent.attention?.pinned ? (
            <Icon name="pin" label="pinned" size="sm" />
          ) : null}
          <RowMarks session={row.session} agent={row.agent} />
        </>
      }
      review={row.session?.metadata.review}
      age={said.age}
      detail={detail}
      actions={
        <>
          {row.session ? (
            <SessionActions
              session={row.session}
              agent={row.agent}
              row={name}
              onRemoved={() => {
                if (selected) {
                  close("inbox");
                }
              }}
            />
          ) : (
            <AgentActions agent={row.agent} row={name} />
          )}
          <RowActions session={row.session} agent={row.agent} />
        </>
      }
    />
  );
}
