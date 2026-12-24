import { Effect } from "effect";
import { useEffect, useState } from "react";
import { Method, type Widget, widgetRefSchema, widgetTemplatesSchema } from "../../api/contracts.ts";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import styles from "./Widgets.module.css";

type Props = {
  items: readonly Widget[];
  current?: string;
  onSelect: (id: string) => void;
  local?: { session: string; pane: string; run?: string };
  onOpen: (id: string) => void;
};

const saved = "saved:";

/** One list: the session's widgets, then the saved ones it does not have open. */
export function WidgetPicker({ items, current, onSelect, local, onOpen }: Props) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const [library, setLibrary] = useState<typeof widgetTemplatesSchema.Type>();
  const [problem, report] = useState("");
  const [busy, setBusy] = useState(false);
  const [reads, setReads] = useState(0);
  const session = local?.session;

  useEffect(() => {
    if (!session) {
      return;
    }

    return mountEffect(store.call(Method.widgetTemplates, {}, widgetTemplatesSchema, 10_000).pipe(Effect.match({
      onSuccess: (result) => { setLibrary(result); report(""); },
      onFailure: ({ message }) => { setLibrary(undefined); report(message); },
    })));
  }, [store, session, reads]);

  function choose(value: string) {
    report("");

    if (!value.startsWith(saved)) {
      onSelect(value);

      return;
    }

    if (!local || busy) {
      return;
    }

    setBusy(true);
    run(store.call(Method.widgetUse, { ...local, template: value.slice(saved.length) }, widgetRefSchema, 10_000).pipe(Effect.match({
      onSuccess: ({ id }) => { setBusy(false); onOpen(id); },
      onFailure: ({ message }) => { setBusy(false); report(message); },
    })));
  }

  const choices = local ? (library?.templates ?? []).filter(({ template }) => !items.some((item) => item.template === template)) : [];
  const empty = !items.length && !choices.length;

  if (empty && !problem) {
    return <p className={styles.picker}>{local && !library ? "Reading widgets…" : "No widgets yet. Ask an agent to show you something as a widget."}</p>;
  }

  return <div className={styles.picker}>
    <select aria-label="Widget" value={current ?? ""} disabled={busy || empty} onFocus={() => setReads((n) => n + 1)} onChange={(event) => choose(event.target.value)}>
      {current ? null : <option value="" disabled>Choose a widget</option>}
      {items.map(({ id, title }) => <option key={id} value={id}>{title}</option>)}
      {items.length && choices.length ? <hr /> : null}
      {choices.map(({ template, title }) => <option key={template} value={saved + template}>
        {choices.some((other) => other.title === title && other.template !== template) ? `${title} · ${template}` : title}
      </option>)}
    </select>
    {problem ? <p role="alert">{problem}</p> : null}
  </div>;
}
