import { SettingWrites } from "../api/setting-writes.ts";

type Key = "sort" | "view";

const queue = new SettingWrites<number, number>();
let sort = 0;
let view = 0;
let turn = 0;
let stable = true;

export function enqueue(key: Key) {
  if (turn >= 4) {
    return;
  }

  turn++;
  const prior = key === "sort" ? sort : view;
  const expected = key === "sort" ? 1 : 2;
  const gate = queue.reserve(key, turn, () => (prior === 0 ? expected : 3));
  stable &&= gate === expected;

  if (key === "sort") {
    sort = turn;
  } else {
    view = turn;
  }
}

export function OnlyTheLatestWaiterForEachSettingCanWrite(): boolean {
  return (
    stable &&
    [1, 2, 3, 4].every(
      (request) =>
        queue.isLatest("sort", request) === (request === sort) &&
        queue.isLatest("view", request) === (request === view),
    )
  );
}
