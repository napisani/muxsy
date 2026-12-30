import { expect, test } from "bun:test";
import fixture from "../../internal/ui/present/testdata/work.json";
import { onlyHere } from "./work.ts";

test.each(fixture.cases)(
  "says work as the picker does: %j",
  ({ work, facts }) => {
    expect(onlyHere(work)).toEqual(facts);
  },
);
