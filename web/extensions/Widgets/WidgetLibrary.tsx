import { Effect, Schema } from "effect";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  Method,
  type Widget,
  widgetRefSchema,
  widgetTemplatesSchema,
} from "../../api/contracts.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { useWidgetAction } from "./useWidgetAction.ts";
import styles from "./Widgets.module.css";

type LibraryWidget = (typeof widgetTemplatesSchema.Type)["templates"][number];

type Props = {
  items: readonly Widget[];
  local: { session: string; pane: string; run?: string };
  onOpen: (id: string) => void;
  onClose: () => void;
  refresh: () => void;
};

export function WidgetLibrary({
  items,
  local,
  onOpen,
  onClose,
  refresh,
}: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const store = useDaemonStore();
  const [library, setLibrary] = useState<readonly LibraryWidget[]>();
  const [failure, report] = useState("");
  const [removing, confirm] = useState<string>();
  const [revision, reload] = useState(0);

  const { busy, problem, perform } = useWidgetAction(() => {
    confirm(undefined);
    setLibrary(undefined);
    report("");
    reload((n) => n + 1);
  });

  useLayoutEffect(() => {
    const panel = dialog.current;
    panel?.showModal();

    return () => panel?.close();
  }, []);

  useEffect(
    () =>
      mountEffect(
        store
          .call(Method.widgetTemplates, {}, widgetTemplatesSchema, 10_000)
          .pipe(
            Effect.match({
              onSuccess: ({ templates }) => setLibrary(templates),
              onFailure: ({ message }) => report(message),
            }),
          ),
      ),
    [store, revision],
  );

  function add({ template, digest }: LibraryWidget) {
    perform(
      store.call(
        Method.widgetUse,
        { ...local, template, digest },
        widgetRefSchema,
        10_000,
      ),
      ({ id }) => onOpen(id),
    );
  }

  function remove(entry: LibraryWidget) {
    perform(
      store.call(Method.widgetLibraryRemove, entry, Schema.Struct({}), 10_000),
      () => {
        setLibrary((entries) => entries?.filter((item) => item !== entry));
        confirm(undefined);
        refresh();
      },
    );
  }

  return (
    <dialog
      ref={dialog}
      className={styles.library}
      aria-label="Widget library"
      onCancel={(event) => {
        event.preventDefault();

        if (!busy) {
          onClose();
        }
      }}
    >
      <header>
        <h2>Widget library</h2>
        <button type="button" disabled={busy} onClick={onClose}>
          Close
        </button>
      </header>
      <p>Adding a widget starts a fresh copy in this session.</p>
      {failure || problem ? <p role="alert">{failure || problem}</p> : null}
      {!library && !failure ? <p role="status">Reading library…</p> : null}
      {library?.length === 0 ? (
        <p role="status">
          No widgets in the library. Choose “Add to library” from a widget’s
          actions to reuse it here.
        </p>
      ) : null}
      <ul>
        {library?.map((entry) => {
          const { template, title } = entry;
          const here = items.some((item) => item.template === template);

          return (
            <li key={template}>
              <div>
                <strong>{title}</strong>
                <small>{template}</small>
              </div>
              {removing === template ? (
                <div
                  className={styles.confirm}
                  role="group"
                  aria-label={`Remove ${title} from library?`}
                >
                  <p>
                    Delete <code>index.html</code> and <code>widget.json</code>{" "}
                    from <code>{template}/</code>? Copies in sessions won’t
                    change.
                  </p>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => confirm(undefined)}
                  >
                    Cancel
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    className={styles.danger}
                    onClick={() => remove(entry)}
                  >
                    Delete files
                  </button>
                </div>
              ) : (
                <>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => add(entry)}
                  >
                    {here ? "Open" : "Add to session"}
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    className={styles.danger}
                    onClick={() => confirm(template)}
                  >
                    Remove from library
                  </button>
                </>
              )}
            </li>
          );
        })}
      </ul>
    </dialog>
  );
}
