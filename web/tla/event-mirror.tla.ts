import type { DaemonEvent } from "../api/contracts.ts";
import { Mirror, synchronizeMirror } from "../api/mirror.ts";
import { agent, list, session } from "../model/fixtures.ts";

type Seq = 0 | 1 | 2 | 3;

type Generation = "old" | "new";

const local = session("sample");
const remote = session("sample", { host: "peer" });
const peer = { name: "peer", freshness: 0, scanned_at: "" };
const remoteAgent = agent("held", { host: peer.name });

const start = list({
  all: [local, remote],
  host_states: [peer],
  agents: [remoteAgent],
});

let mirror = new Mirror(start, 1);
let generation: Generation = "old";
let cursor: Seq = 1;
let localName = "sample";
let hasPeerRow = true;
let hasPeerState = true;
let stable = true;

function removePeer(seq: Seq): DaemonEvent {
  return { seq, type: "host.removed", list: list({ host_states: [peer] }) };
}

export function removeHost(seq: Seq) {
  const before = mirror.list;
  const hadPeer = hasPeerRow;
  mirror.apply(removePeer(seq));

  if (seq > cursor) {
    cursor = seq;
    hasPeerRow = false;
    hasPeerState = false;
  }

  stable =
    stable && before.all.some((row) => row.host === peer.name) === hadPeer;
}

export function announceRemote(seq: Seq) {
  mirror.apply({ seq, type: "session.added", session: remote });

  if (seq > cursor) {
    cursor = seq;
    hasPeerRow = true;
  }
}

export function reconnect(
  next: Generation,
  base: Seq,
  event: Seq,
  snapshot: boolean,
) {
  const image = snapshot
    ? list({ all: [{ ...local, name: "replacement" }] })
    : undefined;

  const result = synchronizeMirror(mirror, generation, {
    seq: base,
    generation: next,
    list: image,
    events: [removePeer(event)],
  });

  const startAt = snapshot ? base : cursor;

  const valid =
    (snapshot || next === generation) &&
    event <= startAt + 1 &&
    Math.max(startAt, event) >= base;

  if (valid) {
    if (!result) {
      stable = false;

      return;
    }

    mirror = result;
    generation = next;

    if (snapshot) {
      cursor = base;
      localName = "replacement";
      hasPeerRow = false;
      hasPeerState = false;
    }

    if (event > cursor) {
      cursor = event;
      hasPeerRow = false;
      hasPeerState = false;
    }
  } else if (result) {
    stable = false;
  }
}

export function stateFollowsSnapshotAndNewerEventsOnly(): boolean {
  return (
    stable &&
    mirror.seq === cursor &&
    mirror.list.all
      .filter((row) => row.host === "local")
      .map((row) => row.name)
      .join() === localName &&
    mirror.list.all.filter((row) => row.host === peer.name).length ===
      Number(hasPeerRow) &&
    mirror.list.host_states.length === Number(hasPeerState) &&
    mirror.list.agents.length === Number(hasPeerState)
  );
}
