import { Freshness } from "../../api/contracts.ts";
import type { DaemonSnapshot } from "../../api/daemonStore.ts";
import { DESKTOP, TABLET, WIDE } from "../../hooks/useWide.ts";
import type { Route, View } from "../route.ts";

export type Details = Readonly<
  Record<string, string | number | boolean | undefined>
>;

/** A compact detail sheet makes the rest of the document inert. */
export function overlayRoot() {
  return (
    document.querySelector(
      'dialog[open]:not([aria-labelledby="feedback-title"])',
    ) ?? document.body
  );
}

function layout(view: View) {
  if (matchMedia(DESKTOP).matches) {
    return "desktop";
  }

  // Sessions and Automations use Split, even in a short landscape window.
  const split =
    view === "inbox" || view === "changes" || view === "files" ? TABLET : WIDE;

  return matchMedia(split).matches ? "tablet" : "phone";
}

function viewDetails(
  parts: ReadonlySet<() => Details>,
  daemon: DaemonSnapshot,
) {
  const details: Record<string, string> = {};

  for (const part of parts) {
    for (const [key, value] of Object.entries(part())) {
      if (value !== undefined && value !== "") {
        details[key] = String(value);
      }
    }
  }

  const session = daemon.list?.all.find(
    (row) =>
      row.host === details.host &&
      (details.session
        ? row.id === details.session
        : row.windows.some((win) =>
            win.panes.some((pane) => pane.id === details.pane),
          )),
  );

  const selected = session?.windows.find((win) =>
    win.panes.some((pane) => pane.id === details.pane),
  );

  return {
    ...details,
    session: session?.id ?? details.session,
    shortId: session?.short_id,
    window: selected?.id ?? details.window,
  };
}

export function capture(
  route: Route,
  daemon: DaemonSnapshot,
  parts: ReadonlySet<() => Details>,
) {
  const viewport = window.visualViewport;

  const hosts = daemon.list?.host_states.map(({ name, freshness }) => {
    const status = Object.entries(Freshness).find(
      ([, value]) => value === freshness,
    )?.[0];

    return `${name}: ${status ?? freshness}`;
  });

  return {
    captured_at: new Date().toISOString(),
    view: route.view,
    layout: layout(route.view),
    width: window.innerWidth,
    height: window.innerHeight,
    details: {
      ...viewDetails(parts, daemon),
      servingHost: daemon.self,
      capturedBuild: daemon.version,
      connection: daemon.connection.state,
      peers: hosts?.join(", ").slice(0, 2048),
      explicitSelection: String(Boolean(route.selected)),
      shell: matchMedia(WIDE).matches ? "wide" : "narrow",
      controls: matchMedia(TABLET).matches ? "regular" : "compact",
      sheet: String(overlayRoot() !== document.body),
      visualViewport: viewport
        ? `${Math.round(viewport.width)} × ${Math.round(viewport.height)} @ ${viewport.scale}`
        : undefined,
      devicePixelRatio: String(window.devicePixelRatio),
      pointer: matchMedia("(pointer: coarse)").matches ? "coarse" : "fine",
      browser: navigator.userAgent.slice(0, 256),
    },
  };
}
