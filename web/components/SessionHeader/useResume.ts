import type { Session } from "../../api/contracts.ts";
import { resumeHref } from "../../app/sourceTarget.ts";
import { useRegistry } from "../../extensions/registry.ts";
import { useLeftOn } from "../../hooks/useChoice.ts";
import { DESKTOP, useMediaQuery } from "../../hooks/useWide.ts";
import { lastView } from "../../model/choices.ts";
import { sessionKey } from "../../model/present.ts";

/** Where a row leads: the view its session was left on, or its chat. On smaller screens a view would cover the list, so rows open the chat. */
export function useResume() {
  const leftOn = useLeftOn(lastView);
  const { views } = useRegistry();
  const desktop = useMediaQuery(DESKTOP);

  return (
    chat: string,
    session: Session | undefined,
    agent?: { pane: string; fromAgent: string },
  ) => {
    const left = desktop && session ? leftOn(sessionKey(session)) : undefined;

    return left && session
      ? (resumeHref(left, session, views, agent) ?? chat)
      : chat;
  };
}
