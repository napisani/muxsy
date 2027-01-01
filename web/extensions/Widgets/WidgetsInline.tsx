import type { ReactNode } from "react";
import type { Session } from "../../api/contracts.ts";
import type { AfterTurn } from "../../components/Conversation/Conversation.tsx";
import { useWidgets } from "./useWidgets.ts";
import { widgetTurns } from "./WidgetTurns.tsx";

/** Draws a session's widgets in the conversation, each under the turn that opened it. */
export function WidgetsInline({
  session,
  address,
  children,
}: {
  session: Session;
  address: string;
  children: (after: AfterTurn | undefined) => ReactNode;
}) {
  const { items, refresh } = useWidgets(session);

  return children(widgetTurns(items ?? [], session.host, address, refresh));
}
