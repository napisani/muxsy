// Runs Pi's extensions as Pi does, for the fake Pi: each line on stdin is an
// event to hand the extensions' handlers, answered with a line once they
// return.
import readline from "node:readline";
import { pathToFileURL } from "node:url";

// Pi runs its extensions in its own process, whose pid they report: the
// fake's, which started this one.
Object.defineProperty(process, "pid", { value: Number(process.env.FAKE_PI_PID) });

const handlers = new Map();
const pi = {
  on(name, handler) {
    if (!handlers.has(name)) handlers.set(name, []);
    handlers.get(name).push(handler);
  },
};
for (const path of process.argv.slice(2)) {
  const extension = await import(pathToFileURL(path).href);
  extension.default(pi);
}
const lines = readline.createInterface({ input: process.stdin });
for await (const line of lines) {
  const { event, data, session } = JSON.parse(line);
  const ctx = {
    mode: "tui",
    sessionManager: { getSessionId: () => session.id, getSessionFile: () => session.file },
  };
  for (const handler of handlers.get(event) ?? []) await handler(data ?? {}, ctx);
  process.stdout.write("ok\n");
}
