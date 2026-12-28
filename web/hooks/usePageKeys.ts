import { useEffect, useEffectEvent } from "react";

/** Page shortcuts must not intercept typing, a terminal, or a nested interaction. */
export function usePageKeys(handle: (event: KeyboardEvent) => void) {
  const onKey = useEffectEvent(handle);

  useEffect(() => {
    function keys(event: KeyboardEvent) {
      if (
        event.defaultPrevented ||
        event.isComposing ||
        event.repeat ||
        document.querySelector(
          "dialog[open], :popover-open, [role=alertdialog]",
        ) ||
        (event.target instanceof HTMLElement &&
          (event.target.isContentEditable ||
            event.target.closest(
              "input, textarea, select, [role=textbox], .xterm",
            )))
      ) {
        return;
      }

      onKey(event);
    }

    window.addEventListener("keydown", keys);

    return () => window.removeEventListener("keydown", keys);
  }, []);
}
