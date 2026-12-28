import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const out = process.argv[2];
const client = await import(pathToFileURL(resolve(out, "muxsy-client.js")));
const adapterPath = resolve(out, "muxsy-agent-state.js");
const adapter = await import(pathToFileURL(adapterPath));

assert.deepEqual(Object.keys(client).sort(), [
  "BrowserClient",
  "PROTOCOL",
  "Refused",
  "RpcError",
  "takePairCode",
]);

assert.deepEqual(Object.keys(adapter), ["default"]);

assert.ok(
  adapter.default instanceof Function,
  "Pi must be able to call the registration export",
);

const adapterCode = readFileSync(adapterPath, "utf8");

for (const builtin of ["child_process", "http"]) {
  assert.match(adapterCode, new RegExp(`\\bfrom\\s*["']node:${builtin}["']`));
}

const license = readFileSync(
  new URL("../public/licenses/effect.txt", import.meta.url),
  "utf8",
);

for (const name of ["muxsy-client.js", "board.js", "muxsy-agent-state.js"]) {
  assert.ok(
    readFileSync(resolve(out, name), "utf8").startsWith(`/*!\n${license}*/`),
    `${name} must retain the Effect license`,
  );
}
