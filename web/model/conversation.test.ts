import { describe, expect, it, test } from "bun:test";
import fixture from "../../internal/ui/present/testdata/turns.json";
import { senderName } from "./queue.ts";
import type { Turn } from "../api/contracts.ts";
import {
  nothingSaid,
  withLatest,
  withOlder,
  workDone,
  type Conversation,
} from "./conversation.ts";

const turn = (id: number, answer = `answer ${id}`): Turn => ({
  id: String(id),
  prompt: `ask ${id}`,
  answer,
});

const page = (turns: Turn[], older?: string) => ({ agent: "a1", turns, older });

const ids = ({ turns }: Conversation) => turns.map(({ id }) => id).join(" ");

describe("a conversation as it is read", () => {
  it("follows the latest page and keeps older turns that were scrolled to", () => {
    let held = withLatest(nothingSaid, page([turn(4), turn(5)], "before 4"));
    held = withOlder(held, "before 4", page([turn(2), turn(3)], "before 2"));
    held = withLatest(held, page([turn(5), turn(6)], "before 5"));

    expect(ids(held)).toBe("2 3 4 5 6");
    expect(held.older).toBe("before 2");
  });

  it("draws again only the turns that changed", () => {
    const held = withLatest(nothingSaid, page([turn(1), turn(2, "half")]));

    expect(withLatest(held, page([turn(1), turn(2, "half")]))).toBe(held);

    const next = withLatest(held, page([turn(1), turn(2, "whole")]));

    expect(next.turns[0]).toBe(held.turns[0] ?? turn(0));
    expect(next.turns[1]?.answer).toBe("whole");
  });

  it("begins again when the latest page joins nothing it holds", () => {
    const held = withLatest(nothingSaid, page([turn(1), turn(2)], "x"));
    const next = withLatest(held, page([turn(8), turn(9)], "before 8"));

    expect(ids(next)).toBe("8 9");
    expect(next.older).toBe("before 8");
    // The older page that was on its way belongs to what is gone.
    expect(withOlder(next, "x", page([turn(0)]))).toBe(next);
    expect(ids(withLatest(next, page([])))).toBe("");
  });
});

test.each(fixture.cases)(
  "says of the work what the picker does: $said",
  ({ turn: done, said }) => {
    expect(workDone(done, Date.parse(fixture.now))).toBe(said);
  },
);

test.each(fixture.senders)(
  "names a sender as the picker does: $name",
  ({ sent, name }) => {
    expect(senderName(sent) ?? "").toBe(name);
  },
);
