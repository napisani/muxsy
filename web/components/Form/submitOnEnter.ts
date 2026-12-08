import type { KeyboardEvent } from "react";

// submitOnEnter sends a form from its text box on Enter, and Shift and Enter
// starts a new line, as the reply box does.
export function submitOnEnter(event: KeyboardEvent<HTMLTextAreaElement>): void {
  if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
    event.preventDefault();
    event.currentTarget.form?.requestSubmit();
  }
}
