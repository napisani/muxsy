import type { KeyboardEvent } from "react";

/** Whether a key belongs to an input method still composing text, such as Japanese. */
export function composingKey({ nativeEvent }: KeyboardEvent): boolean {
  // Safari ends the composition before the Enter that confirms it; only this code tells that Enter apart.
  return nativeEvent.isComposing || nativeEvent.keyCode === 229;
}

// submitOnEnter sends a form from its text box on Enter, and Shift and Enter
// starts a new line, as the reply box does.
export function submitOnEnter(event: KeyboardEvent<HTMLTextAreaElement>): void {
  if (event.key === "Enter" && !event.shiftKey && !composingKey(event)) {
    event.preventDefault();
    event.currentTarget.form?.requestSubmit();
  }
}
