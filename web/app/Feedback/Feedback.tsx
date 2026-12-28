import { Effect, Schema } from "effect";
import {
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { Method } from "../../api/contracts.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useWide } from "../../hooks/useWide.ts";
import type { Route } from "../route.ts";
import { capture, overlayRoot, type Details } from "./capture.ts";
import { ElementPicker } from "./ElementPicker.tsx";
import styles from "./Feedback.module.css";
import { Reports, useFeedbackDetails } from "./useFeedbackDetails.ts";

type Snapshot = ReturnType<typeof capture>;

/** Only explicit view state belongs here, never form values or rendered output. */
export function FeedbackDetails(details: Details) {
  useFeedbackDetails(() => details);

  return null;
}

export function FeedbackButton({
  compactOnly,
  sheet,
}: {
  compactOnly?: boolean;
  sheet?: boolean;
}) {
  const reports = useContext(Reports);

  if (!reports) {
    return null;
  }

  return (
    <button
      className={styles.trigger}
      data-compact-only={compactOnly}
      data-sheet={sheet}
      type="button"
      title="Give feedback"
      aria-label="Give feedback"
      aria-haspopup="dialog"
      onClick={reports.open}
    >
      <Icon name="message" />
    </button>
  );
}

export function Feedback({
  route,
  children,
}: {
  route: Route;
  children: ReactNode;
}) {
  const daemon = useDaemon();
  const [parts] = useState(() => new Set<() => Details>());
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    if (!saved) {
      return;
    }

    const timer = window.setTimeout(() => setSaved(false), 3500);

    return () => window.clearTimeout(timer);
  }, [saved]);

  function open() {
    if (snapshot) {
      return;
    }

    setSaved(false);
    setSnapshot(capture(route, daemon, parts));
  }

  return (
    <Reports.Provider value={daemon.devFeedback ? { open, parts } : null}>
      {children}
      {snapshot ? (
        <Report
          snapshot={snapshot}
          close={(success) => {
            setSaved(success);
            setSnapshot(undefined);
          }}
        />
      ) : null}
      {daemon.devFeedback && saved
        ? createPortal(
            <p className={styles.saved} role="status">
              Saved to the muxsy feedback inbox.
            </p>,
            overlayRoot(),
          )
        : null}
    </Reports.Provider>
  );
}

function reportId() {
  // Plain HTTP on a private network doesn't expose randomUUID.
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) =>
    n.toString(16).padStart(2, "0"),
  ).join("");
}

function Report({
  snapshot,
  close,
}: {
  snapshot: Snapshot;
  close: (saved: boolean) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const store = useDaemonStore();
  const run = useRunEffect();
  const [message, setMessage] = useState("");
  const [target, setTarget] = useState<string>();
  const [picking, setPicking] = useState(false);
  const [sending, setSending] = useState(false);
  const [problem, setProblem] = useState<string>();

  const attempt = useRef<
    { id: string; message: string; target?: string } | undefined
  >(undefined);

  const wide = useWide();

  useLayoutEffect(() => store.deferReload?.(), [store]);

  useLayoutEffect(() => {
    // Crossing Split's breakpoint can put a new detail sheet above this dialog.
    const modal = dialog.current;
    modal?.showModal();

    return () => modal?.close();
  }, [picking, wide]);

  function submit() {
    const text = message.trim();

    if (sending || !text) {
      return;
    }

    if (
      attempt.current?.message !== text ||
      attempt.current.target !== target
    ) {
      attempt.current = { id: reportId(), message: text, target };
    }

    setSending(true);
    run(
      store
        .call(
          Method.uiFeedback,
          { ...attempt.current, context: snapshot },
          Schema.Struct({}),
        )
        .pipe(
          Effect.match({
            onSuccess: () => close(true),
            onFailure: (error) => {
              setSending(false);
              setProblem(error.message);
            },
          }),
        ),
    );
  }

  if (picking) {
    return (
      <ElementPicker
        finish={(label) => {
          if (label) {
            setProblem(undefined);
            setTarget(label);
          }

          setPicking(false);
        }}
      />
    );
  }

  return (
    <dialog
      ref={dialog}
      className={styles.dialog}
      aria-labelledby="feedback-title"
      onCancel={(event) => {
        event.preventDefault();

        if (!sending) {
          close(false);
        }
      }}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <h2 id="feedback-title">Give feedback</h2>
        <p>
          {snapshot.view} · {snapshot.layout} · {snapshot.width} ×{" "}
          {snapshot.height}
        </p>
        <label>
          What happened?
          <textarea
            rows={4}
            maxLength={4000}
            disabled={sending}
            value={message}
            placeholder="What did you do, and what did you expect?"
            onChange={(event) => {
              setProblem(undefined);
              setMessage(event.target.value);
            }}
          />
        </label>
        <div className={styles.row}>
          <button
            type="button"
            disabled={sending}
            onClick={() => setPicking(true)}
          >
            {target ? "Pick another" : "Pick an element"}
          </button>
          {target ? (
            <>
              <span role="status">{target}</span>
              <button
                type="button"
                disabled={sending}
                onClick={() => {
                  setProblem(undefined);
                  setTarget(undefined);
                }}
              >
                Remove
              </button>
            </>
          ) : (
            <span>Optional</span>
          )}
        </div>
        <details>
          <summary>Included diagnostics</summary>
          <pre>{JSON.stringify(snapshot, null, 2)}</pre>
        </details>
        <p>
          Saved privately on {snapshot.details.servingHost} with its build and
          protocol. No screenshot, terminal output, diff or draft is attached.
        </p>
        {problem ? <p role="alert">Save not confirmed: {problem}</p> : null}
        <div className={styles.actions}>
          <button type="button" disabled={sending} onClick={() => close(false)}>
            Cancel
          </button>
          <button type="submit" disabled={sending || !message.trim()}>
            {sending ? "Saving…" : "Save feedback"}
          </button>
        </div>
      </form>
    </dialog>
  );
}
