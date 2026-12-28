import { ReplySlots } from "../api/reply-slots.ts";

let reverse = false;
let interrupted = false;

export function order(outOfOrder: boolean, oldCallerGone: boolean) {
  reverse = outOfOrder;
  interrupted = oldCallerGone;
}

export function ResponsesFollowTheirOwnCallerAndCanOnlySettleItOnce(): boolean {
  const slots = new ReplySlots<string>();
  const first = slots.nextId();
  const second = slots.nextId();

  slots.wait(first, "first");
  slots.wait(second, "second");

  if (interrupted) {
    slots.take(first);
  }

  const answers = (reverse ? [second, first] : [first, second]).map(
    (id) => slots.take(id) ?? "none",
  );

  const before = interrupted ? "none" : "first";

  return (
    first !== second &&
    answers.join() === (reverse ? `second,${before}` : `${before},second`) &&
    slots.take(first) === undefined &&
    slots.take(second) === undefined &&
    slots.take(null) === undefined
  );
}
