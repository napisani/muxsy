import { type ReactNode, useId, useState } from "react";
import { Effect, Schema } from "effect";
import {
  LIFECYCLE_TIMEOUT_MS,
  Method,
  removedSchema,
  type Agent,
  type Session,
} from "../../../api/contracts.ts";
import { HelpButton } from "../../../app/HelpButton.tsx";
import {
  AgentDetails,
  AgentSummary,
} from "../../../components/AgentDetails/AgentDetails.tsx";
import details from "../../../components/AgentDetails/AgentDetails.module.css";
import { Icon } from "../../../components/Icon/Icon.tsx";
import { close } from "../../../app/route.ts";
import { useRunEffect } from "../../../hooks/effectTasks.ts";
import { TABLET, useMediaQuery } from "../../../hooks/useWide.ts";
import type { CallProblem } from "../../../api/rpc.ts";
import { useDaemon, useDaemonStore } from "../../../hooks/useDaemon.ts";
import { displayName, hostOf, qualified } from "../../../model/present.ts";
import { facets } from "../../../model/facet.ts";
import { categoryOf } from "../sessions.ts";
import { SessionLabels } from "./SessionLabels.tsx";
import styles from "./SessionActions.module.css";

type Outcome =
  | { state: "idle" }
  | { state: "busy"; what: string }
  | { state: "done"; message: string }
  | { state: "failed"; message: string };

class RemovalProblem extends Schema.TaggedError<RemovalProblem>()(
  "RemovalProblem",
  { message: Schema.String },
) {}

/** The session's menu. children are the controls of the agent shown in it. */
export function SessionActions({
  session,
  agent,
  children,
  onRemoved = () => close("sessions"),
}: {
  session: Session;
  agent?: Agent;
  children?: ReactNode;
  onRemoved?: () => void;
}) {
  const id = useId();
  const [view, setView] = useState<"closed" | "actions" | "details">("closed");
  const inspecting = view === "details" && agent !== undefined;

  const panel = inspecting
    ? {
        className: details.panel,
        role: "dialog",
        "aria-label": "Agent details",
      }
    : { className: styles.popover };

  const compact = !useMediaQuery(TABLET);
  const store = useDaemonStore();
  const { list } = useDaemon();
  const [outcome, setOutcome] = useState<Outcome>({ state: "idle" });
  const [confirming, setConfirming] = useState(false);
  const host = hostOf(session.host);
  const name = displayName(session.name);
  const rules = facets(list?.facets ?? []);
  const tabs = rules.values("category");
  const category = categoryOf(rules, session);
  const missing = rules.unlisted(session.facets ?? {}, "category");
  const busy = outcome.state === "busy";

  const run = useRunEffect();

  function act(
    what: string,
    action: Effect.Effect<string, CallProblem | RemovalProblem>,
  ) {
    setOutcome({ state: "busy", what });
    run(
      action.pipe(
        Effect.match({
          onSuccess: (message) => setOutcome({ state: "done", message }),
          onFailure: ({ message }) =>
            setOutcome({
              state: "failed",
              message: `Could not ${what}: ${message}`,
            }),
        }),
      ),
    );
  }

  const remove = () => {
    setConfirming(false);
    act(
      `remove ${name}`,
      Effect.gen(function* () {
        const removed = yield* store.call(
          Method.remove,
          {
            session: { host: session.host, id: session.id },
            name: session.name,
          },
          removedSchema,
          LIFECYCLE_TIMEOUT_MS,
        );

        if (removed.failure) {
          return yield* new RemovalProblem({ message: removed.failure });
        }

        onRemoved();

        return [`Removed ${name}.`, ...removed.warnings].join(" ");
      }),
    );
  };

  const move = (to: string) =>
    act(
      `move ${name}`,
      store
        .call(
          Method.set,
          {
            session: qualified(host, session.short_id ?? session.id),
            setting: "category",
            value: to,
          },
          Schema.Unknown,
        )
        .pipe(Effect.as(`Moved ${name} to ${to || "the first category"}.`)),
    );

  const label = (value: string) =>
    act(
      `label ${name}`,
      store
        .call(
          Method.set,
          {
            session: qualified(host, session.short_id ?? session.id),
            setting: "label",
            value,
          },
          Schema.Unknown,
        )
        .pipe(Effect.as(`Labelled ${name} ${value}.`)),
    );

  const removal = confirming ? (
    <span
      className={styles.confirm}
      role="alertdialog"
      aria-label={`Remove ${name}?`}
    >
      Remove {name} and what runs in it?
      <button
        type="button"
        className={styles.danger}
        onClick={() => void remove()}
      >
        Remove
      </button>
      <button type="button" onClick={() => setConfirming(false)}>
        Keep
      </button>
    </span>
  ) : (
    <button
      type="button"
      className={styles.remove}
      disabled={busy}
      onClick={() => setConfirming(true)}
    >
      Remove…
    </button>
  );

  return (
    <>
      <button
        type="button"
        className={styles.open}
        aria-label="Session actions"
        title="Session actions"
        popoverTarget={id}
      >
        <Icon name="sliders" />
      </button>
      <div
        key={agent?.id}
        {...panel}
        id={id}
        popover="auto"
        onToggle={(event) => {
          if (event.newState === "closed") {
            setConfirming(false);
            setView("closed");
          } else {
            setView("actions");
          }
        }}
      >
        {inspecting ? (
          <AgentDetails
            agent={agent}
            panelId={id}
            onBack={() => setView("actions")}
          />
        ) : (
          <>
            {children ? (
              <div className={styles.agent}>
                <h3>Agent</h3>
                {agent && view === "actions" && (
                  <AgentSummary
                    agent={agent}
                    onInspect={() => setView("details")}
                  />
                )}
                {children}
              </div>
            ) : null}
            <h3>Session</h3>
            <div
              className={styles.row}
              role="group"
              aria-label="Session actions"
            >
              {tabs.length > 1 || missing ? (
                <label className={styles.category}>
                  <span>Category</span>
                  <select
                    value={category}
                    disabled={busy}
                    onChange={(event) => void move(event.target.value)}
                  >
                    {missing ? (
                      <option disabled value={category}>
                        {category} [{session.category}]
                      </option>
                    ) : null}
                    {tabs.map((tab) => (
                      <option key={tab} value={tab}>
                        {tab}
                      </option>
                    ))}
                  </select>
                </label>
              ) : null}
              {removal}
              {compact ? <HelpButton /> : null}
            </div>
            <SessionLabels session={session} busy={busy} onSet={label} />
          </>
        )}
      </div>
      {outcome.state === "idle" ? null : (
        <p
          className={outcome.state === "failed" ? styles.problem : styles.note}
          role="status"
        >
          {outcome.state === "busy"
            ? `Working to ${outcome.what}…`
            : outcome.message}
        </p>
      )}
    </>
  );
}
