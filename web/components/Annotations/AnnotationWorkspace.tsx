import { SelectionActions } from "../../extensions/Mount.tsx";
import {
  createContext,
  use,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { deliveryBusy } from "../../model/delivery-state.ts";
import { useChoice } from "../../hooks/useChoice.ts";
import { chatMode } from "../../model/choices.ts";
import { anchorLabel } from "./annotation.ts";
import { ToolsContext, type Editor, type Tools } from "./annotationTools.ts";
import { useAnnotationDraft } from "./draftContext.ts";
import styles from "./Annotations.module.css";

function AnnotationEditor({
  editor,
  onSave,
  onClose,
}: {
  editor: Editor;
  onSave: (body: string) => void;
  onClose: (restore?: boolean) => void;
}) {
  const [body, setBody] = useState(editor.body ?? "");
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLTextAreaElement>(null);
  const id = useId();
  useLayoutEffect(() => {
    const element = dialog.current;

    if (!element) {
      return;
    }

    const viewport = window.visualViewport;

    function fitViewport() {
      if (viewport && element) {
        element.style.setProperty("--visible-height", `${viewport.height}px`);
        element.style.setProperty(
          "--keyboard-inset",
          `${Math.max(0, window.innerHeight - viewport.height - viewport.offsetTop)}px`,
        );
      }
    }

    viewport?.addEventListener("resize", fitViewport);
    viewport?.addEventListener("scroll", fitViewport);
    fitViewport();
    element.showModal();
    input.current?.focus();

    return () => {
      viewport?.removeEventListener("resize", fitViewport);
      viewport?.removeEventListener("scroll", fitViewport);
      element.close();
    };
  }, []);

  return (
    <dialog
      ref={dialog}
      aria-labelledby={id}
      className={styles.dialog}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
    >
      <form
        className={styles.editor}
        onSubmit={(event) => {
          event.preventDefault();

          if (body.trim()) {
            onSave(body.trim());
          }
        }}
      >
        <h2 id={id}>
          {editor.id === undefined ? "New annotation" : "Edit annotation"}
        </h2>
        <div className={styles.preview}>
          <p>{anchorLabel(editor.anchor)}</p>
          {editor.anchor.kind !== "text" ? (
            <pre>{editor.anchor.excerpt}</pre>
          ) : (
            <blockquote>{editor.anchor.excerpt}</blockquote>
          )}
        </div>
        {editor.anchor.kind !== "text" ? (
          <SelectionActions
            selection={editor.anchor}
            addNote={(note) =>
              setBody((text) => (text ? `${text}\n${note}` : note))
            }
          />
        ) : null}
        {editor.selectRange ? (
          <button
            type="button"
            className={styles.range}
            onClick={() => {
              onClose(false);
              editor.selectRange?.(body);
            }}
          >
            Select a line range
          </button>
        ) : null}
        <div className={styles.label}>
          <label htmlFor={`${id}-body`}>Annotation</label>
          <textarea
            id={`${id}-body`}
            ref={input}
            rows={3}
            value={body}
            onChange={(event) => setBody(event.currentTarget.value)}
          />
        </div>
        <div className={styles.actions}>
          <button type="button" onClick={() => onClose()}>
            Cancel
          </button>
          <button
            type="submit"
            className={styles.primary}
            disabled={!body.trim()}
          >
            {editor.id === undefined ? "Add annotation" : "Save annotation"}
          </button>
        </div>
      </form>
    </dialog>
  );
}

type WorkspaceProps = {
  address: string;
  session?: string;
  children: ReactNode;
  composer: ReactNode;
};

/** The agent whose draft a workspace around this one already shows. */
const Shown = createContext<string | undefined>(undefined);

/** Lets a person annotate what is in it, and shows the notes until they are sent. Inside another for the same agent it leaves both to that one. */
export function AnnotationWorkspace(props: WorkspaceProps) {
  const { address, children, composer } = props;

  if (use(Shown) === address) {
    return (
      <>
        {children}
        {composer}
      </>
    );
  }

  return (
    <Shown value={address}>
      <Workspace {...props} />
    </Shown>
  );
}

function Workspace({ address, session, children, composer }: WorkspaceProps) {
  const draft = useAnnotationDraft(address);
  const inboxView = useChoice(chatMode.inbox, session);
  const [editor, setEditor] = useState<Editor>();
  const [expanded, setExpanded] = useState(false);
  const restore = useRef<HTMLElement | null>(null);
  const tray = useRef<HTMLElement>(null);
  const id = useId();
  const count = draft.annotations.length;
  const enabled = !deliveryBusy(draft.delivery);
  const { jump, clearJump } = draft;

  const tools = useMemo<Tools>(
    () => ({
      enabled,
      jump,
      clearJump,
      open: (item, returnFocus) => {
        if (enabled) {
          restore.current =
            returnFocus ??
            (document.activeElement instanceof HTMLElement
              ? document.activeElement
              : null);
          setEditor(item);
        }
      },
    }),
    [clearJump, enabled, jump],
  );

  function close(restoreFocus = true) {
    setEditor(undefined);

    if (restoreFocus) {
      const target = restore.current;
      requestAnimationFrame(() => {
        (target?.getClientRects().length ? target : tray.current)?.focus({
          preventScroll: true,
        });
      });
    }
  }

  const countLabel = `${count} unsent annotation${count === 1 ? "" : "s"}`;

  return (
    <ToolsContext value={tools}>
      <div className={styles.shell}>
        <div className={styles.workspace} data-draft={count > 0}>
          <div className={styles.source}>{children}</div>
          {count > 0 ? (
            <aside
              className={styles.tray}
              ref={tray}
              tabIndex={-1}
              aria-label="Draft annotations"
            >
              <h2 className={styles.trayTitle}>
                Draft annotations <small>{count} unsent</small>
              </h2>
              <button
                type="button"
                className={styles.toggle}
                aria-expanded={expanded}
                aria-controls={id}
                onClick={() => setExpanded(!expanded)}
              >
                {countLabel}
              </button>
              <ul id={id} className={styles.list} data-expanded={expanded}>
                {draft.annotations.map((item) => (
                  <li key={item.id} className={styles.card}>
                    <a
                      href={item.anchor.href}
                      aria-label={`Go to source: ${anchorLabel(item.anchor)}`}
                      onClick={(event) => {
                        if (
                          !event.altKey &&
                          !event.ctrlKey &&
                          !event.metaKey &&
                          !event.shiftKey
                        ) {
                          setExpanded(false);

                          if (
                            item.anchor.kind === "text" &&
                            inboxView.value !== "text"
                          ) {
                            inboxView.choose("text");
                          }

                          draft.jumpTo({ ...item.anchor });
                        }
                      }}
                    >
                      {item.anchor.kind === "text"
                        ? item.anchor.excerpt.replace(/\s+/g, " ").trim()
                        : anchorLabel(item.anchor)}
                    </a>
                    <p>{item.body}</p>
                    <div className={styles.actions}>
                      <button
                        type="button"
                        aria-label={`Edit annotation on ${anchorLabel(item.anchor)}`}
                        disabled={!enabled}
                        onClick={(event) =>
                          tools.open(item, event.currentTarget)
                        }
                      >
                        Edit
                      </button>
                      <button
                        type="button"
                        aria-label={`Remove annotation on ${anchorLabel(item.anchor)}`}
                        disabled={!enabled}
                        onClick={() => draft.remove(item.id)}
                      >
                        Remove
                      </button>
                    </div>
                  </li>
                ))}
              </ul>
            </aside>
          ) : null}
          <div className={styles.composer}>{composer}</div>
        </div>
      </div>
      {editor ? (
        <AnnotationEditor
          editor={editor}
          onClose={close}
          onSave={(body) => {
            draft.save({ anchor: editor.anchor, id: editor.id, body });
            close();
          }}
        />
      ) : null}
    </ToolsContext>
  );
}
