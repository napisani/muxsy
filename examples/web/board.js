import { BrowserClient, takePairCode } from "./muxsy-client.js";

const ui = "session-board";
const status = document.querySelector("#status");
const form = document.querySelector("#pair");
const input = document.querySelector("#code");
const title = document.querySelector("#title");
const rows = document.querySelector("#sessions");

function showSessions(list) {
  const labels = list.all.filter((session) => !session.hidden).map((session) => {
    const name = session.host && session.host !== "local" ? `${session.host}/${session.name}` : session.name;
    return session.freshness > 0 ? `${name} (offline)` : name;
  }).sort();
  rows.replaceChildren(...(labels.length ? labels : ["No sessions to show."]).map((name) => {
    const item = document.createElement("li");
    item.textContent = name;
    return item;
  }));
}

const client = new BrowserClient({
  storageKey: "muxsy.example.session-board.pairing",
  async prepare({ rpc, hello }) {
    if (hello.protocol.major !== 3 || hello.protocol.minor < 21) {
      throw new Error("This page needs Muxsy protocol 3.21 or later in the 3.x family.");
    }
    const config = await rpc.uiConfig(ui);
    title.textContent = typeof config.title === "string" && config.title ? config.title : "Session board";
  },
  update(update) {
    switch (update.kind) {
      case "unpaired":
        form.hidden = false;
        rows.replaceChildren();
        status.textContent = update.refused
          ? "Pairing expired or revoked. Get a new link with muxsy web session-board."
          : "Open a link from muxsy web session-board, or enter its pairing code.";
        break;
      case "connecting":
        form.hidden = true;
        status.textContent = "Connecting to Muxsy…";
        break;
      case "offline":
        status.textContent = `Disconnected; retrying… ${update.problem}`;
        break;
      case "connected":
        status.textContent = "Connected";
        showSessions(update.list);
        break;
      case "sessions":
        showSessions(update.list);
        break;
    }
  },
});

async function pair(code) {
  form.hidden = true;
  status.textContent = "Pairing with Muxsy…";
  try {
    await client.pairWith(code);
  } catch (error) {
    status.textContent = `Could not pair. Get a fresh link with muxsy web session-board. ${error.message}`;
    form.hidden = false;
  }
}

form.addEventListener("submit", (event) => {
  event.preventDefault();
  void pair(input.value.trim());
  input.value = "";
});
const code = takePairCode();
if (code) {
  void pair(code);
} else {
  client.start();
}
