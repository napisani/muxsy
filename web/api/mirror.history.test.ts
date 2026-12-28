import * as fc from "fast-check";
import { expect, it } from "bun:test";
import { list, session } from "../model/fixtures.ts";
import type { DaemonEvent, Session, SessionList } from "./contracts.ts";
import { Mirror } from "./mirror.ts";

const action = fc.record({
  host: fc.constantFrom("local", "beta"),
  id: fc.constantFrom("s1", "s2"),
  kind: fc.constantFrom("replace", "remove", "forgetPeer"),
});

const batch = fc.record({
  snapshot: fc.boolean(),
  actions: fc.array(action, { minLength: 1, maxLength: 6 }),
});

function rows(listing: SessionList) {
  return listing.all
    .map(({ host, short_id, name }) => [host, short_id, name].join("/"))
    .sort();
}

it("converges after replay or snapshot without changing previously published rows", () => {
  fc.assert(
    fc.property(fc.array(batch, { minLength: 1, maxLength: 12 }), (batches) => {
      const authority = new Map<string, Session>();

      for (const host of ["local", "beta"]) {
        authority.set(`${host}/s1`, session(host, { host, short_id: "s1" }));
      }

      const snapshot = () =>
        list({ all: structuredClone([...authority.values()]) });

      let seq = 1;
      let mirror = new Mirror(snapshot(), seq);
      const published = [{ listing: mirror.list, expected: rows(mirror.list) }];
      let previous: DaemonEvent | undefined;

      for (const { actions, snapshot: reset } of batches) {
        const missed: DaemonEvent[] = [];

        for (const { host, id, kind } of actions) {
          seq++;
          const key = `${host}/${id}`;
          const row = session(`v${seq}`, { host, short_id: id });

          if (kind === "forgetPeer") {
            for (const [k, value] of authority) {
              if (value.host === "beta") {
                authority.delete(k);
              }
            }

            missed.push({
              seq,
              type: "host.removed",
              list: list({
                host_states: [
                  { name: "beta", freshness: 0, scanned_at: row.scanned_at },
                ],
              }),
            });
          } else if (kind === "remove") {
            authority.delete(key);
            missed.push({ seq, type: "session.removed", session: row });
          } else {
            const type = authority.has(key)
              ? "session.changed"
              : "session.added";

            authority.set(key, row);
            missed.push({ seq, type, session: structuredClone(row) });
          }
        }

        if (reset) {
          mirror = new Mirror(snapshot(), seq);
        } else {
          if (previous) {
            expect(mirror.apply(previous)).toBe(false);
          }

          for (const event of missed) {
            mirror.apply(event);
          }
        }

        for (const event of missed) {
          expect(mirror.apply(event)).toBe(false);
        }

        previous = missed.at(-1);
        expect(mirror.seq).toBe(seq);
        const expected = rows(snapshot());
        expect(rows(mirror.list)).toEqual(expected);
        published.push({ listing: mirror.list, expected });
      }

      for (const { listing, expected } of published) {
        expect(rows(listing)).toEqual(expected);
      }
    }),
  );
});
