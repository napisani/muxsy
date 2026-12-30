import { useAtomRef } from "@effect/atom-react";
import { Option, Schema } from "effect";
import { AtomRef } from "effect/reactivity";
import { useCallback } from "react";

const KEY =
  typeof location !== "undefined" &&
  new URLSearchParams(location.search).has("preview")
    ? "muxsy.preview-layouts"
    : "muxsy.session-layouts";

const KEPT = 200;

const layoutsSchema = Schema.fromJsonString(
  Schema.Record(Schema.String, Schema.Record(Schema.String, Schema.String)),
);

const decode = Schema.decodeUnknownOption(layoutsSchema);
const stored = Option.liftThrowable(() => localStorage.getItem(KEY));

const store = Option.liftThrowable((text: string) =>
  localStorage.setItem(KEY, text),
);

type Layout = Readonly<Record<string, string>>;

const readLayouts = () => Option.flatMap(stored(), decode);

const state = AtomRef.make<Readonly<Record<string, Layout>>>(
  Option.getOrElse(readLayouts(), () => ({})),
);

/** Keeps how a session looks in this browser, by its key. */
export function rememberLayout(session: string, change: Layout): void {
  // Another tab may have saved since this one read; without storage the page still remembers.
  const { [session]: before = {}, ...others } = Option.getOrElse(
    readLayouts(),
    () => state.value,
  );

  if (
    Object.entries(change).every(
      ([name, value]) =>
        before[name] === value && state.value[session]?.[name] === value,
    )
  ) {
    return;
  }

  const next = Object.fromEntries(
    [...Object.entries(others), [session, { ...before, ...change }]].slice(
      -KEPT,
    ),
  );

  state.set(next);
  store(JSON.stringify(next));
}

/** How a session was left, or nothing if it has not been open in this browser. */
export function useSessionLayouts() {
  return useAtomRef(state);
}

/** A choice each session keeps for itself. Without a session it is not kept. */
export function useSessionChoice(
  session: string | undefined,
  name: string,
): [string | undefined, (value: string | undefined) => void] {
  const layouts = useSessionLayouts();

  const choose = useCallback(
    (value: string | undefined) => {
      if (session) {
        rememberLayout(session, { [name]: value ?? "" });
      }
    },
    [session, name],
  );

  return [session ? layouts[session]?.[name] || undefined : undefined, choose];
}

/** An on or off choice each session keeps for itself. Without a session it is not kept. */
export function useSessionSwitch(
  session: string | undefined,
  name: string,
  initially: boolean,
): [boolean, (on: boolean) => void] {
  const [saved, choose] = useSessionChoice(session, name);
  const set = useCallback((on: boolean) => choose(on ? "on" : "off"), [choose]);

  return [saved ? saved === "on" : initially, set];
}
