import { afterEach, beforeEach, expect, it } from "bun:test";
import { takePairCode } from "../api/pairing.ts";
import { inNativeApp, takeNativeApp, tellNativeApp } from "./native.ts";

let sent: string[] = [];

function open(fragment: string) {
  history.replaceState(null, "", `/${fragment}`);
  takeNativeApp();
}

beforeEach(() => {
  sent = [];
  window.muxsyNative = { postMessage: (message) => sent.push(message) };
});

afterEach(() => {
  delete window.muxsyNative;
  delete document.documentElement.dataset.native;
  document.body.replaceChildren();
  sessionStorage.clear();
  open("");
});

it("does nothing in a browser", () => {
  open("#/settings");
  tellNativeApp({ type: "badge", count: 2 });
  expect(inNativeApp()).toBe(false);
  expect(location.hash).toBe("#/settings");
  expect(document.documentElement.dataset.native).toBeUndefined();
  expect(sent).toEqual([]);
});

it("takes its app out of the address and leaves the pairing code", () => {
  open("#pair=CODE&native=macos&bridge=secret");
  expect(location.hash).toBe("#pair=CODE");
  expect(takePairCode("#/inbox")).toBe("CODE");
  expect(document.documentElement.dataset.native).toBe("macos");
  tellNativeApp({ type: "badge", count: 2 });
  expect(sent).toEqual(['muxsy:{"type":"badge","count":2,"token":"secret"}']);
});

it("still knows its app after a reload", () => {
  open("#native=android&bridge=secret");
  expect(location.hash).toBe("");
  open("#/inbox");
  expect(inNativeApp()).toBe(true);
  expect(location.hash).toBe("#/inbox");
});

it("ignores an app that is unknown or gives no token", () => {
  open("#native=toaster&bridge=secret");
  expect(inNativeApp()).toBe(false);
  open("#native=ios");
  expect(inNativeApp()).toBe(false);
});

it("opens another site in the system browser, and its own links itself", () => {
  open("#native=macos&bridge=secret");
  document.body.innerHTML = `<a id="out" href="https://elsewhere.invalid/pull/1" target="_blank"><b>PR</b></a><a id="in" href="#/sessions">Sessions</a>`;
  document.querySelector<HTMLElement>("#in")?.click();
  expect(sent).toEqual([]);

  const click = new MouseEvent("click", { bubbles: true, cancelable: true });
  document.querySelector("#out b")?.dispatchEvent(click);
  expect(click.defaultPrevented).toBe(true);
  expect(sent).toEqual([
    'muxsy:{"type":"open","url":"https://elsewhere.invalid/pull/1","token":"secret"}',
  ]);
});
