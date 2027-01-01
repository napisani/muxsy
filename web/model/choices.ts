import { Option, Schema } from "effect";
import type { Selection } from "./facet.ts";
import { SortOrder } from "./preferences.ts";

/** One thing a person sets about how muxsy looks, and who shares it. Kept as text, which may be another version's or a hand's. */
export type Choice<T> = {
  key: string;
  /** "all": one for the whole client. "session": each session its own. "both": each its own, and one not opened before starts with the last made in any. */
  reach: "all" | "session" | "both";
  initially: T;
  /** Undefined for text that says nothing. */
  read: (text: string) => T | undefined;
  write: (value: T) => string;
};

type Declared<T> = Pick<Choice<T>, "key" | "initially"> &
  Partial<Pick<Choice<T>, "reach">>;

function oneOf<const T extends string>(
  values: readonly T[],
  { reach = "all", ...rest }: Declared<NoInfer<T>>,
): Choice<T> {
  return {
    ...rest,
    reach,
    read: (text) => {
      const lower = text.trim().toLowerCase();

      return values.find((value) => value === lower);
    },
    write: (value) => value,
  };
}

const text = (key: string, reach: Choice<string>["reach"] = "all") =>
  ({
    key,
    reach,
    initially: "",
    read: (kept) => kept || undefined,
    write: (value) => value,
  }) satisfies Choice<string>;

const onOff = (
  key: string,
  reach: Choice<boolean>["reach"] = "all",
): Choice<boolean> => ({
  key,
  reach,
  initially: false,
  read: (kept) => (kept ? kept === "on" : undefined),
  write: (value) => (value ? "on" : "off"),
});

/** A width someone dragged to, undefined where the page picks its own. */
const pixels = (key: string): Choice<number | undefined> => ({
  key,
  reach: "all",
  initially: undefined,
  read: (kept) => (Number(kept) > 0 ? Number(kept) : undefined),
  write: (value) => (value === undefined ? "" : String(value)),
});

function record<T>(
  key: string,
  values: Schema.Codec<T, unknown>,
): Choice<Readonly<Record<string, T>>> {
  const schema = Schema.fromJsonString(Schema.Record(Schema.String, values));
  const decode = Schema.decodeUnknownOption(schema);
  const encode = Schema.encodeSync(schema);

  return {
    key,
    reach: "all",
    initially: {},
    read: (kept) => Option.getOrUndefined(decode(kept)),
    write: (value) => (Object.keys(value).length > 0 ? encode(value) : ""),
  };
}

export type ChatMode = "terminal" | "text";

export type ChatSurface = "inbox" | "sessions";

/** The chat as text or as its terminal. */
export const chatMode: Record<ChatSurface, Choice<ChatMode>> = {
  inbox: oneOf(["text", "terminal"], {
    key: "inbox_view",
    reach: "both",
    initially: "text",
  }),
  sessions: oneOf(["text", "terminal"], {
    key: "view",
    reach: "both",
    initially: "terminal",
  }),
};

/** Whether the chat shows beside a session's other views. */
export const chatAlongside = onOff("session_alongside", "both");

/** The chat's width beside a widget or another view. */
export const chatWidth = pixels("chat_width");

/** The link to the view a session was left on, empty for its chat. */
export const lastView = text("section", "session");

/** The list beside what is open, in Inbox, Sessions and every view inside a session. */
export const listHidden = onOff("list_hidden");

export const listWidth = pixels("list_width");

export const sessionSort = oneOf(Object.values(SortOrder), {
  key: "sort",
  initially: SortOrder.recency,
});

export const sessionTab = text("category");

const selection = (key: string): Choice<Selection> =>
  record(key, Schema.Array(Schema.String));

/** How each list is filtered and grouped, by facet. */
export const listFacets = {
  sessions: {
    filter: selection("sessions_filter"),
    group: text("sessions_group"),
  },
  inbox: { filter: selection("inbox_filter"), group: text("inbox_group") },
};

/** The last revision hidden of each widget; an update shows it again. */
export const hiddenWidgets = record("widgets_hidden", Schema.Int);
