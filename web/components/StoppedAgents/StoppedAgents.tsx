import { Effect } from "effect";
import { useState } from "react";
import {
  LOCAL_HOST,
  Method,
  WORKTREE_TIMEOUT_MS,
  madeSchema,
  type StoppedAgent,
} from "../../api/contracts.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { useNow } from "../../hooks/useNow.ts";
import { useOpenWhenListed } from "../../hooks/useOpenWhenListed.ts";
import { ago, displayName, originText } from "../../model/present.ts";
import styles from "./StoppedAgents.module.css";

function address(agent: StoppedAgent): string {
  return agent.host && agent.host !== LOCAL_HOST
    ? `${agent.host}/${agent.id}`
    : agent.id;
}

/** Stopped agents, each with Resume; resuming opens the session it runs in. */
export function StoppedAgents({
  agents,
  showSession = true,
}: {
  agents: readonly StoppedAgent[];
  showSession?: boolean;
}) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const now = useNow();
  const open = useOpenWhenListed();
  const [busy, setBusy] = useState<string>();
  const [problem, setProblem] = useState<{ id: string; message: string }>();

  const [tuning, setTuning] = useState<
    Record<string, { model?: string; effort?: string }>
  >({});

  function resume(agent: StoppedAgent) {
    const target = address(agent);

    const { model, effort } = tuning[target] ?? {};

    setBusy(target);
    setProblem(undefined);
    run(
      store
        .call(
          Method.resume,
          {
            agent: target,
            model: model?.trim() || undefined,
            effort: effort?.trim() || undefined,
          },
          madeSchema,
          WORKTREE_TIMEOUT_MS,
        )
        .pipe(
          Effect.match({
            onSuccess: (made) => {
              setBusy(undefined);
              open({ host: agent.host ?? LOCAL_HOST, id: made.session });
            },
            onFailure: ({ message }) => {
              setBusy(undefined);
              setProblem({ id: target, message });
            },
          }),
        ),
    );
  }

  return (
    <ul className={styles.list}>
      {agents.map((agent) => {
        const target = address(agent);

        const facts = [
          agent.kind,
          showSession && agent.session_name
            ? displayName(agent.session_name)
            : undefined,
          agent.host && agent.host !== LOCAL_HOST ? agent.host : undefined,
          ago(agent.seen, now),
          originText(agent),
        ].filter(Boolean);

        return (
          <li key={target} className={styles.row}>
            <span className={styles.name} title={agent.dir}>
              {facts.join(" · ")}
            </span>
            <code className={styles.id}>{target}</code>
            {(["model", "effort"] as const).map((field) => (
              <input
                key={field}
                aria-label={`${field === "model" ? "Model" : "Effort"} for ${target}`}
                placeholder={field}
                size={field === "model" ? 13 : 7}
                value={tuning[target]?.[field] ?? ""}
                onChange={(event) =>
                  setTuning({
                    ...tuning,
                    [target]: {
                      ...tuning[target],
                      [field]: event.target.value,
                    },
                  })
                }
              />
            ))}
            <button
              type="button"
              disabled={busy !== undefined}
              aria-label={`Resume ${agent.kind} ${target}`}
              onClick={() => resume(agent)}
            >
              {busy === target ? "Resuming…" : "Resume"}
            </button>
            {problem?.id === target ? (
              <p className={styles.problem} role="alert">
                Could not resume: {problem.message}
              </p>
            ) : null}
          </li>
        );
      })}
    </ul>
  );
}
