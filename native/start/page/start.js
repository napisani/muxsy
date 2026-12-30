// The page the app opens on. It goes straight to the person's home host, and
// shows itself only when there is none, or it does not answer.

/** @typedef {{ url: string, name: string, local?: boolean }} Home */

// Another site must not drive this page, or its list of hosts, from a frame.
if (top !== self) {
  throw new Error("The start page does not run in a frame.");
}

const KEY = "homes";
const OPEN_TIMEOUT_MS = 8000;
// The port muxsy's guide has a host listen on, for an address without one.
const PORT = "7323";
const $ = (id) => document.getElementById(id);

/** @type {{ platform: string, token: string, local: boolean }} */
let app;

/** @returns {Home[]} the hosts paired so far, the last opened first */
function homes() {
  try {
    return JSON.parse(localStorage.getItem(KEY)) ?? [];
  } catch {
    return [];
  }
}

function save(all) {
  localStorage.setItem(KEY, JSON.stringify(all));
}

async function ask(path) {
  const reply = await (await fetch(path)).json();
  if (reply.problem) {
    // Go words an error without a capital or a stop.
    throw new Error(
      `${reply.problem[0].toUpperCase()}${reply.problem.slice(1)}.`,
    );
  }
  return reply;
}

/** Leaves for a host's page, telling it which app shows it. */
function leave(home, code) {
  save([home, ...homes().filter((other) => other.url !== home.url)]);
  const fragment = new URLSearchParams(code ? { pair: code } : {});
  fragment.set("native", app.platform);
  fragment.set("bridge", app.token);
  // Back must not return here, which would only open the host again.
  location.replace(`${home.url}#${fragment}`);
  // WebKit keeps this page when the next one does not load, and says nothing.
  setTimeout(() => choose(`${home.name} did not open.`), OPEN_TIMEOUT_MS);
}

async function openLocal() {
  const page = await ask("/local.json");
  const paired = homes().some((home) => home.local && home.url === page.url);
  const code = paired ? undefined : (await ask("/local/code.json")).code;
  leave({ ...page, local: true }, code);
}

async function open(home) {
  if (home.local) {
    return openLocal();
  }
  await reach(home.url, home.name);
  leave(home);
}

async function reach(url, name) {
  try {
    return await ask(`/probe/${encodeURIComponent(new URL(url).host)}`);
  } catch {
    throw new Error(
      `${name} does not answer. Check that it is on and that this device is on its network or tailnet.`,
    );
  }
}

/** Reads a link muxsy web prints, or an address typed by hand. */
function parseLink(text) {
  const whole = text.includes("://");
  const address = whole ? text : `http://${text}`;
  const link = URL.canParse(address) ? new URL(address) : undefined;
  if (link?.protocol !== "http:") {
    throw new Error(
      "That is not a host. Use the link muxsy web prints, or an address such as 100.64.0.1:7323.",
    );
  }
  const code = new URLSearchParams(link.hash.slice(1)).get("pair");
  link.hash = "";
  if (!whole && !link.port) {
    link.port = PORT;
  }
  return { url: link.href.replace(/#$/, ""), host: link.hostname, code };
}

async function openLink(text, typedCode) {
  const link = parseLink(text);
  const code = link.code || typedCode;
  const paired = homes().find((home) => home.url === link.url);
  if (paired && !code) {
    return open(paired);
  }
  const { name } = await reach(link.url, link.host);
  if (code) {
    leave({ url: link.url, name }, code);
  } else {
    askCode(name);
  }
}

function askCode(name) {
  choose();
  $("code-row").hidden = false;
  $("code-hint").textContent =
    `This app is not paired with ${name} at this address. Run muxsy web there, and enter what follows pair= in the link.`;
  $("code").focus();
}

function busy(on) {
  $("opening").hidden = !on;
  $("choose").hidden = on;
}

/** Runs what leaves for a host, and shows the choices if it could not. */
async function attempt(task) {
  $("problem").textContent = "";
  busy(true);
  try {
    await task();
  } catch (error) {
    choose(error.message);
  }
}

function choose(problem = "") {
  const saved = homes();
  busy(false);
  $("code-row").hidden = true;
  $("code").value = "";
  $("problem").textContent = problem;
  $("saved").hidden = saved.length === 0;
  $("local").hidden = !app.local || saved.some((home) => home.local);
  $("homes").replaceChildren(
    ...saved.map((home) => {
      const row = document.createElement("li");
      const go = document.createElement("button");
      const address = document.createElement("small");
      const forget = document.createElement("button");
      go.type = forget.type = "button";
      address.textContent = home.local
        ? "This computer"
        : new URL(home.url).host;
      go.append(home.name, address);
      go.addEventListener("click", () => attempt(() => open(home)));
      forget.textContent = "Forget";
      forget.setAttribute("aria-label", `Forget ${home.name}`);
      forget.addEventListener("click", () => {
        save(homes().filter((other) => other.url !== home.url));
        choose();
      });
      row.append(go, forget);
      return row;
    }),
  );
}

$("local").addEventListener("click", () => attempt(openLocal));
$("add").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(() => openLink($("link").value.trim(), $("code").value.trim()));
});
// A code is one host's.
$("link").addEventListener("input", () => {
  $("code-row").hidden = true;
  $("code").value = "";
});

app = await ask("/native.json");

// The app holds scripts for the page until a page says it is ready. Wails'
// own runtime would, but on Android it is served as JSON and does not load.
const bridge =
  window.muxsyNative ??
  window.webkit?.messageHandlers?.external ??
  window.chrome?.webview;
bridge?.postMessage("wails:runtime:ready");

// Only Android's activity scans. It answers with the code's text, or with
// nothing when its scanner could not start.
if (app.platform === "android" && window.muxsyNative) {
  $("scan").hidden = false;
  $("scan").addEventListener("click", () =>
    window.muxsyNative.postMessage("muxsy:scan"),
  );
  window.muxsyNative.onmessage = ({ data }) =>
    data
      ? attempt(() => openLink(data))
      : choose(
          "The scanner did not start. Android may still be downloading it: try again in a minute, or paste the link.",
        );
}

const reason = location.hash.slice(1);
const [last, ...others] = homes();
if (reason === "unpaired" || reason === "revoked") {
  save(others);
}
if (reason === "unpaired" && last?.local) {
  await attempt(openLocal);
} else if (reason === "unpaired" || reason === "revoked") {
  choose(last ? `${last.name} does not accept this app. Pair it again.` : "");
} else if (reason === "failed") {
  choose(last ? `${last.name} did not open.` : "");
} else if (reason === "choose" || !(last || app.local)) {
  choose();
} else {
  await attempt(() => (last ? open(last) : openLocal()));
}
