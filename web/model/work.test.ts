import { expect, test } from "bun:test";
import fixture from "../../internal/ui/present/testdata/work.json";
import { agent, session } from "./fixtures.ts";
import { markedWork, onlyHere } from "./work.ts";

test.each(fixture.cases)(
  "says and marks work as the picker does: %j",
  ({ work, agents, facts, marked }) => {
    const row = { ...session("web"), metadata: { work } };
    const own = agents.map((state) => agent("a1", { state }));

    expect(onlyHere(work)).toEqual(facts);
    expect(markedWork(row, own).length > 0).toBe(marked);
  },
);
