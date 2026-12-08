import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { DaemonStore } from "./api/daemonStore.ts";
import { App } from "./app/App.tsx";
import { takePairCode } from "./api/pairing.ts";
import { href } from "./app/route.ts";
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
      <DaemonContext value={store}>
        <App />
      </DaemonContext>
    </StrictMode>,
  );
}

const code = takePairCode(href("inbox"));
if (import.meta.env.DEV && import.meta.env.MODE === "mock") {
  document.title = "Muxsy — Mock preview";
  void import("./preview/MockDaemon.ts").then(({ MockDaemon }) => mount(new MockDaemon()));
} else {
  const store = new DaemonStore();
  if (code) {
    void store.pairWith(code);
  } else {
    store.start();
  }
  mount(store);
}
