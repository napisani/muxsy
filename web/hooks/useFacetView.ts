import { Effect, Option, Schema } from "effect";
import { useState } from "react";
import type { Selection } from "../model/facet.ts";
import { useRunEffect } from "./effectTasks.ts";
import { useDaemon, useDaemonStore } from "./useDaemon.ts";

const selectionSchema = Schema.fromJsonString(
  Schema.Record(Schema.String, Schema.Array(Schema.String)),
);

const decode = Schema.decodeUnknownOption(selectionSchema);
const encode = Schema.encodeSync(selectionSchema);

/** How one list is filtered and grouped, remembered as the picker's lists are. */
export function useFacetView(list: "sessions" | "inbox") {
  const { settings } = useDaemon();
  const store = useDaemonStore();
  const run = useRunEffect();

  const selected: Selection = Option.getOrElse(
    decode(settings[`${list}_filter`]),
    () => ({}),
  );

  // An inbox grouped before these settings stays grouped by category.
  const group =
    settings[`${list}_group`] ??
    (list === "inbox" && settings.inbox_group_by_category === "on"
      ? "category"
      : "");

  const [unsaved, setUnsaved] = useState(false);

  const write = (key: string, value: string) =>
    run(
      store.setSetting(key, value).pipe(
        Effect.match({
          onSuccess: () => setUnsaved(false),
          onFailure: () => setUnsaved(true),
        }),
      ),
    );

  const select = (next: Selection) =>
    write(`${list}_filter`, Object.keys(next).length > 0 ? encode(next) : "");

  return {
    selected,
    group,
    /** The last choice holds here but was not remembered. */
    unsaved,
    setGroup: (key: string) => write(`${list}_group`, key),
    clear: () => select({}),
    toggle: (key: string, value: string) => {
      const held = selected[key] ?? [];

      const values = held.includes(value)
        ? held.filter((known) => known !== value)
        : [...held, value];

      const rest = Object.entries(selected).filter(([held]) => held !== key);

      select(
        Object.fromEntries(
          values.length ? [...rest, [key, values] as const] : rest,
        ),
      );
    },
  };
}

export type FacetView = ReturnType<typeof useFacetView>;
