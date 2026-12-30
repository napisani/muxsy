import { Data, Effect } from "effect";

class CopyRefused extends Data.TaggedError("CopyRefused")<{
  cause?: unknown;
}> {}

/** Puts text on the clipboard. A page served over plain HTTP from another host has no clipboard API, only the older command. */
export function copyText(text: string): Effect.Effect<void, CopyRefused> {
  return window.isSecureContext
    ? Effect.tryPromise({
        try: () => navigator.clipboard.writeText(text),
        catch: (cause) => new CopyRefused({ cause }),
      })
    : Effect.suspend(() =>
        copyByCommand(text) ? Effect.void : Effect.fail(new CopyRefused({})),
      );
}

function copyByCommand(text: string): boolean {
  const from = document.activeElement;
  const field = document.createElement("textarea");
  field.value = text;
  field.readOnly = true;
  field.style.position = "fixed";
  field.style.opacity = "0";
  document.body.append(field);
  field.select();
  const copied = document.execCommand("copy");
  field.remove();

  if (from instanceof HTMLElement) {
    from.focus({ preventScroll: true });
  }

  return copied;
}
