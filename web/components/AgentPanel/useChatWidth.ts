import { useCallback } from "react";
import { useResizable } from "../ResizeHandle/useResizable.ts";
import { useChoice } from "../../hooks/useChoice.ts";
import { chatWidth } from "../../model/choices.ts";

/** The chat's width beside a widget or another view: one choice for every session. share is the part of the room it takes before one is made. */
export function useChatWidth(active: boolean, share: number) {
  const { value: saved, choose } = useChoice(chatWidth);

  const limitsOf = useCallback(
    (container: number, rem: number) => {
      const min = Math.min(20 * rem, Math.floor(container / 2));

      return { min, max: container - min, initial: container * share };
    },
    [share],
  );

  return useResizable({
    active,
    limitsOf,
    saved,
    onSettle: choose,
  });
}
