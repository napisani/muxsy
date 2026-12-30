import { RegistryProvider } from "@effect/atom-react";
import { Clock, Effect } from "effect";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { DaemonStore } from "./api/daemonStore.ts";
import { App } from "./app/App.tsx";
import { takePairCode } from "./api/pairing.ts";
import { href } from "./app/route.ts";
import { takeNativeApp } from "./app/native.ts";
import { DaemonContext, type WebDaemon } from "./hooks/useDaemon.ts";
import "./styles/theme.css";
import "./styles/base.css";

function mount(store: WebDaemon): void {
  const root = document.getElementById("root");

  if (!root) {
    throw new Error("muxsy's page is missing its root element");
  }

  createRoot(root).render(
    <StrictMode>
      <RegistryProvider>
        <DaemonContext value={store}>
          <App />
        </DaemonContext>
      </RegistryProvider>
    </StrictMode>,
  );
}

takeNativeApp();

const code = takePairCode(href("inbox"));

if (
  process.env.NODE_ENV === "development" &&
  (await fetch("/__muxsy_preview")).status === 204
) {
  document.title = "Muxsy — Mock preview";
  Effect.runFork(
    Effect.gen(function* () {
      const { MockDaemon } = yield* Effect.promise(
        () => import("./preview/MockDaemon.ts"),
      );

      const now = yield* Clock.currentTimeMillis;

      mount(new MockDaemon(now));
    }),
  );
} else {
  const store = new DaemonStore();

  window.addEventListener("pagehide", (event) => {
    if (!event.persisted) {
      Effect.runFork(store.dispose());
    }
  });

  if (code) {
    Effect.runFork(store.pairWith(code));
  } else {
    store.start();
  }

  mount(store);
}
