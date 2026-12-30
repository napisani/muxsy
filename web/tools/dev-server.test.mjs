/** @jest-environment node */
import { expect, test } from "bun:test";
import { request } from "node:http";
import { startDevServer } from "./dev-server.mjs";

const hostname = "127.0.0.1";

function start(mode, daemon) {
  return startDevServer({ hostname, port: 0, daemon, mode });
}

function fixture() {
  const seen = [];
  const closed = Promise.withResolvers();

  const upstream = Bun.serve({
    hostname,
    port: 0,
    async fetch(req, server) {
      const { pathname, search } = new URL(req.url);
      const host = req.headers.get("host");
      const origin = req.headers.get("origin");
      const authorization = req.headers.get("authorization");
      const body = await req.text();

      seen.push({
        path: pathname + search,
        host,
        origin,
        method: req.method,
        authorization,
        body,
      });

      if (pathname === "/v1/noise" && search === "?reject") {
        return new Response("rejected upstream", {
          status: 403,
          headers: { "x-fixture": "denied" },
        });
      }

      if (req.headers.get("upgrade") === "websocket" && server.upgrade(req)) {
        return;
      }

      return new Response("synthetic upstream", {
        status: 202,
        headers: {
          "x-fixture": "same response",
          "content-security-policy": "default-src 'none'",
        },
      });
    },
    websocket: {
      open(ws) {
        ws.send("ready");
      },
      message(ws, value) {
        ws.send(value);
      },
      close() {
        closed.resolve();
      },
    },
  });

  return { upstream, seen, closed: closed.promise };
}

function probeResponse(url, { host = url.host, upgrade = false } = {}) {
  return new Promise((resolve, reject) => {
    const headers = { Host: host, Origin: url.origin };

    if (upgrade) {
      Object.assign(headers, {
        Connection: "Upgrade",
        Upgrade: "websocket",
        "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==",
        "Sec-WebSocket-Version": "13",
      });
    }

    const req = request(url, { headers });

    req.on("response", async (res) => {
      try {
        const chunks = [];

        for await (const chunk of res) {
          chunks.push(chunk);
        }

        resolve({
          status: res.statusCode,
          fixture: res.headers["x-fixture"],
          body: Buffer.concat(chunks).toString(),
        });
      } catch (error) {
        reject(error);
      }
    });
    req.on("upgrade", (_response, socket) => {
      socket.destroy();
      resolve({ status: 101 });
    });
    req.on("error", reject);
    req.end();
  });
}

test("forwards hello and public assets but not loopback peer routes", async () => {
  const { upstream, seen } = fixture();

  const dev = await start(
    "development",
    new URL("/scope%2Fdev/", upstream.url),
  );

  try {
    const headers = { Origin: dev.url.origin, Authorization: "Bearer fixture" };

    const hello = await fetch(new URL("/v1/hello?raw=%2f;literal", dev.url), {
      headers,
    });

    expect(hello.status).toBe(202);
    expect(hello.headers.get("x-fixture")).toBe("same response");
    expect(await hello.text()).toBe("synthetic upstream");
    expect(seen[0]).toEqual({
      path: "/scope%2Fdev/v1/hello?raw=%2f;literal",
      host: dev.url.host,
      origin: dev.url.origin,
      method: "GET",
      authorization: "Bearer fixture",
      body: "",
    });

    const paths = ["/_plugins/synthetic.js?rev=2", "/widget-frame.html?rev=3"];

    await Promise.all(
      paths.map(async (path) => {
        const asset = await fetch(new URL(path, dev.url), { headers });

        expect(asset.status).toBe(202);
        expect(asset.headers.get("content-security-policy")).toBe(
          "default-src 'none'",
        );
        expect(await asset.text()).toBe("synthetic upstream");
        const scopedPath = `/scope%2Fdev${path}`;

        expect(seen.find((entry) => entry.path === scopedPath)).toMatchObject({
          path: scopedPath,
          host: dev.url.host,
          origin: dev.url.origin,
        });

        const upgrade = await probeResponse(new URL(path, dev.url), {
          upgrade: true,
        });

        expect(upgrade.status).not.toBe(101);
      }),
    );

    await Promise.all(
      ["/v1/pair", "/v1/ticket"].map(async (path) => {
        const response = await fetch(new URL(path, dev.url), {
          method: "POST",
          headers,
          body: "data",
        });

        expect(response.status).toBe(404);
      }),
    );

    const rpc = await probeResponse(new URL("/v1/rpc", dev.url), {
      upgrade: true,
    });

    expect(rpc.status).toBe(404);

    const favicon = await fetch(new URL("/favicon.svg", dev.url));

    expect(await favicon.text()).toContain("<svg");
    expect(seen).toHaveLength(3);
  } finally {
    await dev.stop();
    await upstream.stop(true);
  }
  // The first test builds the Go helper with an empty compiler cache.
}, 60_000);

test("relays two-way WebSocket text and bytes, preserving admission headers and teardown", async () => {
  const { upstream, seen, closed } = fixture();
  const dev = await start("development", upstream.url.href);
  const url = new URL("/v1/noise?protocol=4.0", dev.url);

  url.protocol = "ws:";

  const ws = new WebSocket(url, { headers: { Origin: dev.url.origin } });

  try {
    ws.binaryType = "arraybuffer";

    const frames = await new Promise((resolve, reject) => {
      const frames = [];

      ws.addEventListener("error", reject, { once: true });
      ws.addEventListener("message", ({ data }) => {
        frames.push(data);

        switch (frames.length) {
          case 1:
            ws.send("echo");
            break;
          case 2:
            ws.send(new Uint8Array([1, 2, 255]));
            break;
          case 3:
            resolve(frames);
            break;
        }
      });
    });

    expect(frames).toEqual([
      "ready",
      "echo",
      new Uint8Array([1, 2, 255]).buffer,
    ]);
    expect(seen).toEqual([
      {
        path: "/v1/noise?protocol=4.0",
        host: dev.url.host,
        origin: dev.url.origin,
        method: "GET",
        authorization: null,
        body: "",
      },
    ]);

    const clientClosed = new Promise((resolve) => {
      ws.addEventListener("close", resolve, { once: true });
    });

    await dev.stop();
    await Promise.all([clientClosed, closed]);
  } finally {
    ws.close();
    await dev.stop();
    await upstream.stop(true);
  }
});

test("preserves an upstream rejected upgrade status", async () => {
  const { upstream, seen } = fixture();
  const dev = await start("development", upstream.url.href);

  try {
    const response = await probeResponse(new URL("/v1/noise?reject", dev.url), {
      upgrade: true,
    });

    expect(response).toEqual({
      status: 403,
      fixture: "denied",
      body: "rejected upstream",
    });
    expect(seen[0]).toMatchObject({
      host: dev.url.host,
      origin: dev.url.origin,
      path: "/v1/noise?reject",
    });
  } finally {
    await dev.stop();
    await upstream.stop(true);
  }
});

test("mock bypasses upstream; port is strict; stop releases it", async () => {
  const { upstream, seen } = fixture();
  const dev = await start("mock", upstream.url.href);

  try {
    const paths = ["/v1/hello", "/_plugins/synthetic.js", "/widget-frame.html"];

    await Promise.all(
      paths.map(async (path) => {
        const response = await fetch(new URL(path, dev.url), {
          headers: { accept: "text/html" },
        });

        expect(response.status).not.toBe(202);
        await response.text();
      }),
    );

    const upgrade = await probeResponse(new URL("/v1/noise", dev.url), {
      upgrade: true,
    });

    expect(upgrade.status).toBe(404);
    expect(seen).toEqual([]);
    await expect(
      startDevServer({ hostname, port: Number(dev.url.port), mode: "mock" }),
    ).rejects.toThrow();
  } finally {
    await dev.stop();
    await upstream.stop(true);
  }

  const reused = await startDevServer({
    hostname,
    port: Number(dev.url.port),
    mode: "mock",
  });

  await reused.stop();
});

test.each(["mock", "development"])(
  "%s rejects an unexpected Host before serving any route",
  async (mode) => {
    const { upstream, seen } = fixture();
    const dev = await start(mode, upstream.url.href);

    try {
      const favicon = new URL("/favicon.svg", dev.url);

      expect((await probeResponse(favicon)).status).toBe(200);
      expect((await probeResponse(favicon, { host: "localhost" })).status).toBe(
        403,
      );
      expect(
        (await probeResponse(favicon, { host: dev.url.hostname })).status,
      ).toBe(403);
      expect(
        (
          await probeResponse(new URL("/v1/rpc", dev.url), {
            host: "unexpected.invalid",
            upgrade: true,
          })
        ).status,
      ).toBe(403);
      expect(seen).toEqual([]);
    } finally {
      await dev.stop();
      await upstream.stop(true);
    }
  },
);

test("normal mode rejects a busy port and releases its own listener", async () => {
  const daemon = "http://127.0.0.1:1";
  const dev = await start("development", daemon);
  const options = { hostname, port: dev.port, daemon, mode: "development" };

  try {
    await expect(startDevServer(options)).rejects.toThrow("failed to start");
  } finally {
    await dev.stop();
  }

  const reused = await startDevServer(options);

  await reused.stop();
  // It starts three servers, and a busy machine takes seconds over each.
}, 20_000);
