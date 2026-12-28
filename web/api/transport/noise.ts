import {
  NqHandshake,
  chachaPoly,
  noiseNn,
  sha256H,
  type TransportState,
} from "@lukeburns/clatterjs";

import { Schema } from "effect";

const text = Schema.is(Schema.String);
const encoder = new TextEncoder();
const decoder = new TextDecoder("utf-8", { fatal: true });
const recordSize = 65535;
const overhead = 17;
const chunk = recordSize - overhead;
const final = 0x80;
const maxMessage = 16 * 1024 * 1024;

export type Message = string | Uint8Array;

export function handshake(initiator: boolean) {
  return new NqHandshake(noiseNn(), {
    initiator,
    cipher: chachaPoly,
    hash: sha256H,
    prologue: encoder.encode("muxsy/1"),
    rng: (length) => crypto.getRandomValues(new Uint8Array(length)),
  });
}

/** Only the responder's authenticated empty payload can unlock application writes. */
export function initiate() {
  const exchange = handshake(true);
  const first = new Uint8Array(32);
  exchange.writeMessage(new Uint8Array(), first);

  return {
    first,
    finish(answer: Message) {
      if (text(answer) || answer.length !== 48) {
        throw new Error("Invalid Noise handshake response");
      }

      exchange.readMessage(answer, new Uint8Array());
      const state = exchange.finalize();

      return {
        seal: (message: Message) => seal(state, message),
        unseal: (frame: Message) => unseal(state, frame),
      };
    },
  };
}

/** One WebSocket message holds one or more records, never partial application data. */
export function seal(state: TransportState, message: Message) {
  const kind = text(message) ? 1 : 2;
  const data = text(message) ? encoder.encode(message) : message;
  const count = Math.max(1, Math.ceil(data.length / chunk));
  const output = new Uint8Array(data.length + count * overhead);
  const buffer = new Uint8Array(1 + Math.min(chunk, data.length));

  for (let i = 0; i < count; i++) {
    const part = data.subarray(i * chunk, (i + 1) * chunk);
    buffer[0] = kind | (i === count - 1 ? final : 0);
    buffer.set(part, 1);
    state.send(
      buffer.subarray(0, part.length + 1),
      output.subarray(i * recordSize),
    );
  }

  return output;
}

/** The authenticated final bit prevents joining or splitting records between messages. */
export function unseal(state: TransportState, frame: Message): Message {
  if (
    text(frame) ||
    frame.length < overhead ||
    frame.length > maxMessage + Math.ceil(maxMessage / chunk) * overhead
  ) {
    throw new Error("Invalid encrypted frame");
  }

  const result = new Uint8Array(
    frame.length - Math.ceil(frame.length / recordSize) * overhead,
  );

  let kind = 0;

  for (let offset = 0; offset < frame.length; offset += recordSize) {
    const record = state.receiveVec(
      frame.subarray(offset, offset + recordSize),
    );

    const header = record[0];
    const last = offset + recordSize >= frame.length;

    if (
      header === undefined ||
      ((header & final) !== 0) !== last ||
      (offset > 0 && record.length === 1)
    ) {
      throw new Error("Invalid record boundary");
    }

    const next = header & ~final;

    if ((next !== 1 && next !== 2) || (kind !== 0 && kind !== next)) {
      throw new Error("Invalid message type");
    }

    kind = next;
    result.set(record.subarray(1), (offset / recordSize) * chunk);
  }

  return kind === 1 ? decoder.decode(result) : result;
}
