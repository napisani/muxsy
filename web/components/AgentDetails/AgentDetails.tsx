import { Fragment, useId, useState } from "react";
import { LOCAL_HOST, type Agent } from "../../api/contracts.ts";
import { useNow } from "../../hooks/useNow.ts";
import {
  ago,
  asking,
  contextLeft,
  elapsed,
  hostOf,
  originText,
  stateText,
} from "../../model/present.ts";
import { Icon } from "../Icon/Icon.tsx";
import styles from "./AgentDetails.module.css";

function selection(agent: Agent) {
  return [agent.model, agent.effort && `effort ${agent.effort}`]
    .filter(Boolean)
    .join(" · ");
}

export function AgentStatus({ agent }: { agent: Agent }) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const now = useNow();
  const context = !agent.restored && contextLeft(agent);
  const host = hostOf(agent.host);

  const metadata = [
    !agent.restored &&
      now > 0 &&
      ago(agent.attention?.returned_at ?? agent.since, now),
    host !== LOCAL_HOST && host,
    selection(agent),
    originText(agent),
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <>
      <button
        type="button"
        className={styles.status}
        popoverTarget={id}
        aria-haspopup="dialog"
        title="Show agent details"
      >
        <span>
          {stateText(agent)}
          {metadata && <span className={styles.metadata}> · {metadata}</span>}
        </span>
        {context && (
          <span className={styles.capacity}>~{context.percent}% left</span>
        )}
        <span className="visually-hidden"> — Show agent details</span>
      </button>
      <div
        id={id}
        popover="auto"
        role="dialog"
        aria-label="Agent details"
        className={styles.panel}
        onToggle={(event) => setOpen(event.newState === "open")}
      >
        {open && <AgentDetails agent={agent} panelId={id} />}
      </div>
    </>
  );
}

export function AgentSummary({
  agent,
  onInspect,
}: {
  agent: Agent;
  onInspect: () => void;
}) {
  const now = useNow("seconds");
  const context = !agent.restored && contextLeft(agent);
  const a = agent.activity;
  const start = asking(agent) ? agent.since : a?.turn_started;

  return (
    <div className={styles.summary}>
      <p>{[agent.kind, selection(agent)].filter(Boolean).join(" · ")}</p>
      <p>
        {[
          stateText(agent),
          now && start && !agent.restored && elapsed(start, now),
          now &&
            a?.last_tool &&
            a.tool_at &&
            `last tool: ${a.last_tool} ${elapsed(a.tool_at, now)} ago`,
        ]
          .filter(Boolean)
          .join(" · ")}
      </p>
      {context && <p>Context left ~{context.percent}%</p>}
      <button
        type="button"
        className={styles.inspect}
        ref={focus}
        onClick={onInspect}
      >
        Show run details <Icon name="chevron" size="sm" />
      </button>
    </div>
  );
}

function focus(button: HTMLButtonElement | null) {
  button?.focus({ preventScroll: true });
}

function Facts({
  title,
  rows,
}: {
  title?: string;
  rows: Record<string, string | undefined>;
}) {
  const visible = Object.entries(rows).filter(([, value]) => value);

  if (visible.length === 0) {
    return null;
  }

  return (
    <>
      {title && <h4>{title}</h4>}
      <dl>
        {visible.map(([label, value]) => (
          <Fragment key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </Fragment>
        ))}
      </dl>
    </>
  );
}

function activity(agent: Agent, now: number) {
  const a = agent.activity;

  return {
    State: stateText(agent),
    Failure: agent.resources?.failure,
    "Waiting for input":
      !agent.restored && asking(agent) && now > 0
        ? elapsed(agent.since, now)
        : undefined,
    "Current turn":
      a?.turn_started && !agent.restored && now > 0
        ? elapsed(a.turn_started, now)
        : undefined,
    "Last turn":
      a?.last_started && a.last_ended
        ? elapsed(a.last_started, Date.parse(a.last_ended))
        : undefined,
    "Last activity": age(a?.last_activity, now),
    "Last tool": [a?.last_tool, age(a?.tool_at, now)]
      .filter(Boolean)
      .join(" · "),
    "Oldest queued message":
      a?.queued_since && now > 0 ? elapsed(a.queued_since, now) : undefined,
  };
}

function age(at: string | undefined, now: number) {
  return at && now > 0 ? `${elapsed(at, now)} ago` : undefined;
}

export function AgentDetails({
  agent,
  panelId,
  onBack,
}: {
  agent: Agent;
  panelId: string;
  onBack?: () => void;
}) {
  const now = useNow("seconds");
  const resources = agent.resources;
  const context = contextLeft(agent);
  const request = resources?.request;
  const usage = request?.usage;

  return (
    <>
      <div className={styles.heading}>
        {onBack && (
          <button type="button" ref={focus} onClick={onBack}>
            <Icon name="chevron" size="sm" /> Back
          </button>
        )}
        <h3>Agent details</h3>
        <button
          type="button"
          aria-label="Close agent details"
          ref={onBack ? undefined : focus}
          popoverTarget={panelId}
          popoverTargetAction="hide"
        >
          <Icon name="close" />
        </button>
      </div>
      <div className={styles.body}>
        <Facts
          rows={{
            Program: agent.kind,
            Host: hostOf(agent.host),
            Origin: originText(agent),
            "Selected model": agent.model,
            "Reasoning effort": agent.effort,
            "First observed": age(agent.selection_since, now),
          }}
        />
        <Facts title="Activity" rows={activity(agent, now)} />
        <Facts
          title="Context"
          rows={{
            Remaining: context && `~${context.percent}%`,
            "Tokens left":
              context &&
              `~${context.remaining.toLocaleString()} of ${context.window.toLocaleString()}`,
            Estimated: age(context?.at, now),
            "Last compaction": age(resources?.compacted_at, now),
          }}
        />
        {request && (
          <Facts
            title="Last request"
            rows={{
              "Input tokens": usage?.input.toLocaleString(),
              "Output tokens": usage?.output.toLocaleString(),
              "Cache read": usage?.cache_read.toLocaleString(),
              "Cache written": usage?.cache_write.toLocaleString(),
              Duration:
                request.duration_ms !== undefined
                  ? `${request.duration_ms.toLocaleString()} ms`
                  : undefined,
              Observed: age(request.at, now),
            }}
          />
        )}
      </div>
    </>
  );
}
