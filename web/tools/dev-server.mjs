import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { parseArgs } from "node:util";
import page from "../index.html";

function serveFrontend(unix, mock) {
  return Bun.serve({
    unix,
    development: { hmr: false, console: false },
    routes: {
      "/": page,
      "/*": { GET: page, HEAD: page },
      "/favicon.svg": Bun.file("public/favicon.svg"),
      "/font-licenses/*": { dir: "./public/font-licenses" },
      "/licenses/*": { dir: "./public/licenses" },
      "/__muxsy_preview": new Response(null, {
        status: mock ? 204 : 200,
        headers: { "cache-control": "no-store" },
      }),
    },
  });
}

function serveMock({ hostname, port, unix }) {
  return Bun.serve({
    hostname,
    port,
    development: false,
    fetch(request, server) {
      const authority = request.headers.get("host")?.toLowerCase();
      const expected = server.url.host;

      if (
        authority !== expected &&
        !(server.port === 80 && authority === `${expected}:80`)
      ) {
        return new Response("unexpected Host", { status: 403 });
      }

      if (request.headers.has("upgrade")) {
        return new Response(null, { status: 404 });
      }

      const target = new URL(request.url);

      target.host = "localhost";

      return fetch(new Request(target, request), {
        unix,
        redirect: "manual",
        decompress: false,
      });
    },
  });
}

async function startProxy({ hostname, port, daemon, unix, directory, signal }) {
  const binary = join(directory, "proxy");

  const build = Bun.spawn(["go", "build", "-o", binary, "./tools/dev-proxy"], {
    stdout: "inherit",
    stderr: "inherit",
    signal,
  });

  if ((await build.exited) !== 0) {
    throw new Error("could not build the Muxsy development proxy");
  }

  signal?.throwIfAborted();

  return Bun.spawn([binary, hostname, String(port), unix], {
    env: { ...process.env, MUXSY_DAEMON: daemon },
    stdin: "pipe",
    stdout: "pipe",
    stderr: "inherit",
  });
}

export async function startDevServer({
  hostname,
  port,
  mode,
  daemon = process.env.MUXSY_DAEMON ?? "http://127.0.0.1:7323",
  signal,
}) {
  const url = new URL(
    `http://${hostname.includes(":") ? `[${hostname}]` : hostname}/`,
  );

  const bindHost = url.hostname.replace(/^\[|\]$/g, "");
  const mock = mode === "mock";
  const directory = await mkdtemp(join(tmpdir(), "muxsy-"));
  const unix = join(directory, "ui");

  // A private socket prevents bypassing ingress Host validation on Bun routes.
  let frontend;
  let proxy;

  async function dispose() {
    await frontend?.stop(true);
    await rm(directory, { recursive: true });
  }

  try {
    frontend = serveFrontend(unix, mock);

    if (mock) {
      const server = serveMock({ hostname: bindHost, port, unix });

      return {
        url: server.url,
        port: server.port,
        async stop() {
          await server.stop(true);
          await dispose();
        },
      };
    }

    proxy = await startProxy({
      hostname: bindHost,
      port,
      daemon,
      unix,
      directory,
      signal,
    });
    const ready = (await proxy.stdout.text()).trim();

    if (!/^\d+$/.test(ready)) {
      throw new Error("the Muxsy development proxy failed to start");
    }

    url.port = ready;
    const stopped = proxy.exited.then(dispose);

    return {
      url,
      port: Number(ready),
      async stop() {
        if (proxy.exitCode === null) {
          proxy.stdin.end();
        }

        await stopped;
      },
    };
  } catch (error) {
    if (proxy?.exitCode === null) {
      proxy.stdin.end();
      await proxy.exited;
    }

    await dispose();
    throw error;
  }
}

if (import.meta.main) {
  const { values } = parseArgs({
    args: Bun.argv.slice(2),
    options: {
      host: { type: "string", default: "localhost" },
      port: { type: "string", default: "5173" },
      mode: { type: "string", default: "development" },
      strictPort: { type: "boolean" },
    },
  });

  const port = Number(values.port);

  if (!/^\d+$/.test(values.port) || port > 65535) {
    throw new Error("--port must be an integer from 0 to 65535");
  }

  const shutdown = new AbortController();
  const stop = () => shutdown.abort();

  process.once("SIGINT", stop);
  process.once("SIGTERM", stop);

  try {
    const server = await startDevServer({
      hostname: values.host,
      port,
      mode: values.mode,
      signal: shutdown.signal,
    });

    if (shutdown.signal.aborted) {
      await server.stop();
    } else {
      shutdown.signal.addEventListener("abort", () => server.stop(), {
        once: true,
      });
      process.stdout.write(`Muxsy dev server: ${server.url}\n`);
    }
  } catch (error) {
    if (!shutdown.signal.aborted) {
      throw error;
    }
  }
}
