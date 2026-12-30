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
import { Icon } from "../../../components/Icon/Icon.tsx";
import { useRunEffect } from "../../../hooks/effectTasks.ts";
import { TABLET, useMediaQuery } from "../../../hooks/useWide.ts";
import type { CallProblem } from "../../../api/rpc.ts";
import { ForkLink } from "../../../components/AgentPanel/ForkLink.tsx";
import { Marks } from "../../../components/Marks/Marks.tsx";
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

/** A menu behind a ⋯ button. Every row of a list has one, so what it holds is mounted only while it is open. */
function Menu({
  label,
  row = false,
  onClose,
  children,
}: {
  label: string;
  /** Set in a list row, which shows the button when it is pointed at. */
  row?: boolean;
  onClose?: () => void;
  children: ReactNode;
}) {
  const id = useId();
  const [open, setOpen] = useState(false);

  return (
    <>
      <button
        type="button"
        className={row ? `${styles.open} ${styles.inRow}` : styles.open}
        aria-label={label}
        title={label}
        popoverTarget={id}
      >
        <Icon name="more" />
      </button>
      <div
        id={id}
        popover="auto"
        className={styles.popover}
        onBeforeToggle={(event) => setOpen(event.newState === "open")}
        onToggle={(event) => {
          if (event.newState === "closed") {
            onClose?.();
          }
        }}
      >
        {open ? children : null}
      </div>
    </>
  );
}

function AgentChoices({ agent }: { agent: Agent }) {
  return (
    <div className={styles.agent}>
      <Marks agent={agent} address={qualified(hostOf(agent.host), agent.id)} />
      <ForkLink agent={agent} />
    </div>
  );
}

const labelOf = (row: string | undefined, label: string) =>
  row === undefined ? label : `Actions for ${row}`;

/** The same menu for an agent no listed session shows: only what is done to the agent. */
export function AgentActions({ agent, row }: { agent: Agent; row?: string }) {
  return (
    <Menu
      key={agent.id}
      label={labelOf(row, "Agent actions")}
      row={row !== undefined}
    >
      <AgentChoices agent={agent} />
    </Menu>
  );
}

/** The session's one menu. What is done to agent, when one is named, comes first. */
export function SessionActions({
  session,
  agent,
  row,
  onRemoved,
}: {
  session: Session;
  agent?: Agent;
  /** The name of the list row the menu is in, which says only what failed. */
  row?: string;
  onRemoved: () => void;
}) {
  const store = useDaemonStore();
  const [outcome, setOutcome] = useState<Outcome>({ state: "idle" });
  const [confirming, setConfirming] = useState(false);
  const host = hostOf(session.host);
  const name = displayName(session.name);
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
      <Menu
        key={agent?.id}
        label={labelOf(row, "Session actions")}
        row={row !== undefined}
        onClose={() => setConfirming(false)}
      >
        {agent ? <AgentChoices agent={agent} /> : null}
        <div
          className={styles.session}
          role="group"
          aria-label="Session actions"
        >
          <Category session={session} busy={busy} onMove={move} />
          <SessionLabels session={session} busy={busy} onSet={label} />
          <div className={styles.row}>
            {removal}
            {row === undefined ? <CompactHelp /> : null}
          </div>
        </div>
      </Menu>
      {outcome.state === "idle" ||
      (row !== undefined && outcome.state === "done") ? null : (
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

/** On a small screen the page's own help button is out of reach. */
function CompactHelp() {
  return useMediaQuery(TABLET) ? null : <HelpButton />;
}

function Category({
  session,
  busy,
  onMove,
}: {
  session: Session;
  busy: boolean;
  onMove: (category: string) => void;
}) {
  const { list } = useDaemon();
  const rules = facets(list?.facets ?? []);
  const tabs = rules.values("category");
  const category = categoryOf(rules, session);
  const missing = rules.unlisted(session.facets ?? {}, "category");

  return tabs.length > 1 || missing ? (
    <label className={styles.category}>
      <span>Category</span>
      <select
        value={category}
        disabled={busy}
        onChange={(event) => onMove(event.target.value)}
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
  ) : null;
}
