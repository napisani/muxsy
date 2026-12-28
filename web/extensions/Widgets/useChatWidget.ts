import { Option, Schema } from "effect";
import type { Widget } from "../../api/contracts.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

const SETTING_HIDDEN = "widgets_hidden";

/** The last revision hidden of each widget; an update shows it again. */
const hiddenSchema = Schema.fromJsonString(
  Schema.Record(Schema.String, Schema.Int),
);

const readHidden = Schema.decodeUnknownOption(hiddenSchema);

export function useChatWidget(item?: Widget) {
  const { settings } = useDaemon();
  const store = useDaemonStore();

  const hidden = Option.getOrElse(
    readHidden(settings[SETTING_HIDDEN] ?? "{}"),
    () => ({}),
  );

  if (!item) {
    return undefined;
  }

  const records = new Map(Object.entries(hidden));
  const isHidden = records.get(item.id) === item.revision;
  records.delete(item.id);

  if (!isHidden) {
    records.set(item.id, item.revision);
  }

  return {
    isHidden,
    toggle: store.setSetting(
      SETTING_HIDDEN,
      JSON.stringify(Object.fromEntries([...records].slice(-50))),
    ),
  };
}
