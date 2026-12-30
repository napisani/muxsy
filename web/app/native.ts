import { Option, Schema } from "effect";

const KEY = "muxsy.native";

const platforms = ["macos", "linux", "windows", "ios", "android"] as const;

const nativeAppSchema = Schema.fromJsonString(
  Schema.Struct({
    platform: Schema.Literals(platforms),
    // A sandboxed widget can reach the app's bridge too, but not this.
    token: Schema.NonEmptyString,
  }),
);

type NativeApp = typeof nativeAppSchema.Type;

/** What the page asks of the native app showing it. */
export type NativeMessage =
  | { type: "badge"; count: number }
  | { type: "open"; url: string }
  /** Unpaired is a page that never paired; revoked, one that no longer is. */
  | { type: "home"; reason?: "unpaired" | "revoked" };

type Post = (message: string) => void;

declare global {
  interface Window {
    webkit?: { messageHandlers?: { external?: { postMessage: Post } } };
    chrome?: { webview?: { postMessage: Post } };
    muxsyNative?: { postMessage: Post };
  }
}

const decode = Schema.decodeUnknownOption(nativeAppSchema);
const encode = Schema.encodeSync(nativeAppSchema);

// A reload keeps the session's storage, but not the address the app opened.
const stored = Option.liftThrowable(() => sessionStorage.getItem(KEY));

const store = Option.liftThrowable((nativeApp: NativeApp) =>
  sessionStorage.setItem(KEY, encode(nativeApp)),
);

let nativeApp: NativeApp | undefined;

function bridge() {
  return (
    window.muxsyNative ??
    window.webkit?.messageHandlers?.external ??
    window.chrome?.webview
  );
}

/**
 * Reads who opened the page out of its address, before anything else reads the
 * fragment, and leaves a pairing code there. In a browser it does nothing.
 */
export function takeNativeApp(): void {
  const fragment = new URLSearchParams(location.hash.slice(1));

  const opened = decode(
    JSON.stringify({
      platform: fragment.get("native"),
      token: fragment.get("bridge"),
    }),
  );

  if (Option.isSome(opened)) {
    store(opened.value);
    fragment.delete("native");
    fragment.delete("bridge");
    const rest = fragment.toString();

    history.replaceState(
      null,
      "",
      `${location.pathname}${location.search}${rest ? `#${rest}` : ""}`,
    );
  }

  nativeApp = Option.getOrUndefined(
    Option.orElse(opened, () => Option.flatMap(stored(), decode)),
  );

  if (!nativeApp) {
    return;
  }

  document.documentElement.dataset.native = nativeApp.platform;
  document.addEventListener("click", openOutside);
}

/** Whether a native app shows the page. It does not change while it is open. */
export function inNativeApp(): boolean {
  return nativeApp !== undefined;
}

/** Asks the native app for something, or does nothing in a browser. */
export function tellNativeApp(message: NativeMessage): void {
  if (nativeApp) {
    bridge()?.postMessage(
      `muxsy:${JSON.stringify({ ...message, token: nativeApp.token })}`,
    );
  }
}

// An app's web view has no tab to open another site in.
function openOutside(event: MouseEvent): void {
  const link =
    event.target instanceof Element
      ? event.target.closest<HTMLAnchorElement>("a[href]")
      : null;

  if (link && link.origin !== location.origin && !event.defaultPrevented) {
    event.preventDefault();
    tellNativeApp({ type: "open", url: link.href });
  }
}
