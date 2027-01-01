import { Effect } from "effect";
import { useState } from "react";
import { listFacets } from "../model/choices.ts";
import { useRunEffect } from "./effectTasks.ts";
import { useChoice } from "./useChoice.ts";

/** How one list is filtered and grouped, remembered as the picker's lists are. */
export function useFacetView(list: keyof typeof listFacets) {
  const filter = useChoice(listFacets[list].filter);
  const group = useChoice(listFacets[list].group);
  const run = useRunEffect();
  const selected = filter.value;
  const [unsaved, setUnsaved] = useState(false);

  const write = <E>(save: Effect.Effect<void, E>) =>
    run(
      save.pipe(
        Effect.match({
          onSuccess: () => setUnsaved(false),
          onFailure: () => setUnsaved(true),
        }),
      ),
    );

  return {
    selected,
    group: group.value,
    /** The last choice holds here but was not remembered. */
    unsaved,
    setGroup: (key: string) => write(group.save(key)),
    clear: () => write(filter.save({})),
    toggle: (key: string, value: string) => {
      const held = selected[key] ?? [];

      const values = held.includes(value)
        ? held.filter((known) => known !== value)
        : [...held, value];

      const rest = Object.entries(selected).filter(([held]) => held !== key);

      write(
        filter.save(
          Object.fromEntries(
            values.length ? [...rest, [key, values] as const] : rest,
          ),
        ),
      );
    },
  };
}

export type FacetView = ReturnType<typeof useFacetView>;
