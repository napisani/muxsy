import { expect, it } from "bun:test";
import { handshake, initiate, seal, unseal } from "./noise.ts";

function connect() {
  const server = handshake(false);
  const client = initiate();

  server.readMessage(client.first, new Uint8Array());
  const answer = new Uint8Array(48);
  server.writeMessage(new Uint8Array(), answer);

  return { server: server.finalize(), client: client.finish(answer) };
}

it("preserves text across a split Unicode character and ordered terminal bytes", () => {
  const { client, server } = connect();
  const text = "a".repeat(65517) + "🌊".repeat(18000);
  const wire = client.seal(text);

  expect(unseal(server, wire)).toBe(text);

  for (const size of [0, 1, 65518, 65519, 131036]) {
    const data = new Uint8Array(size).fill(255);
    expect(client.unseal(seal(server, data))).toEqual(data);
  }
});

it("rejects plaintext, malformed handshakes and replayed records", () => {
  expect(() => initiate().finish("plaintext")).toThrow();
  expect(() => initiate().finish(new Uint8Array(48))).toThrow();

  const { client, server } = connect();
  const frame = seal(server, "secret");

  expect(client.unseal(frame)).toBe("secret");
  expect(() => client.unseal(frame)).toThrow();
  expect(() => client.unseal("secret")).toThrow();
});

it("rejects both a truncated message and a modified last record", () => {
  for (const truncate of [true, false]) {
    const { client, server } = connect();
    const frame = seal(server, "x".repeat(70000));
    const received = truncate ? frame.slice(0, 65535) : frame;

    if (!truncate) {
      received[65535] = (received[65535] ?? 0) ^ 1;
    }

    expect(() => client.unseal(received)).toThrow();
  }
});
