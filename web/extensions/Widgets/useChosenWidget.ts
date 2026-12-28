import { useState } from "react";
import type { Session, Widget } from "../../api/contracts.ts";
import { useSessionChoice } from "../../hooks/useSessionLayout.ts";
import { sessionKey } from "../../model/present.ts";
import { newestWidget } from "./newest.ts";

/** The widget to show: the one chosen, else the newest. `name` is what the session keeps the choice under. */
export function useChosenWidget(
  session: Session,
  name: string,
  items: readonly Widget[] | undefined,
) {
  const newest = newestWidget(items ?? []);
  const [selected, select] = useState<string>();
  // What was chosen last time holds until an agent opens or updates another.
  const [left, leave] = useSessionChoice(sessionKey(session), name);
  const [lastChosen, newestThen] = left?.split(" ") ?? [];

  // A widget someone opens or updates while another is chosen stays in the list.
  const chosen =
    selected ?? (newestThen === newest?.id ? lastChosen : undefined);

  return {
    newest,
    current: items?.find((item) => item.id === chosen) ?? newest,
    choose: (id: string) => {
      select(id);
      leave(`${id} ${newest?.id}`);
    },
  };
}
