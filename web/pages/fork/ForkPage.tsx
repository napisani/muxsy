import { Effect } from "effect";
import { useState, type FormEvent } from "react";
import {
  ErrorCode,
  Method,
  RpcError,
  WORKTREE_TIMEOUT_MS,
  madeSchema,
} from "../../api/contracts.ts";
import { FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { href } from "../../app/route.ts";
import form from "../../components/Form/Form.module.css";
import { Field } from "../../components/Form/Field.tsx";
import { PromptInput } from "../../components/PromptInput/PromptInput.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useOpenWhenListed } from "../../hooks/useOpenWhenListed.ts";
import { displayName, hostOf, place, qualified } from "../../model/present.ts";

type Submitting =
  { state: "idle" } | { state: "busy" } | { state: "failed"; problem: string };

// ForkPage is the picker's fork form: a new agent of the same kind on a copy
// of an agent's conversation, in a new worktree off its line or a new session
// in its directory. It opens the session the fork made.
export function ForkPage({ address }: { address?: string }) {
  const store = useDaemonStore();
  const { list } = useDaemon();
  const [name, setName] = useState("");
  const [model, setModel] = useState("");
  const [effort, setEffort] = useState("");
  const [here, setHere] = useState(false);
  const [prompt, setPrompt] = useState("");
  const [submitting, setSubmitting] = useState<Submitting>({ state: "idle" });
  const run = useRunEffect();
  const open = useOpenWhenListed();

  const agent = list?.agents.find(
    (candidate) => qualified(hostOf(candidate.host), candidate.id) === address,
  );

  if (!list || !address) {
    return (
      <p className={form.page} role="status">
        {list
          ? "Choose an agent to fork from its panel."
          : "Connecting to the daemon…"}
      </p>
    );
  }

  if (!agent) {
    return (
      <p className={form.page} role="status">
        That agent is gone. <a href={href("inbox")}>Back to the inbox</a>
      </p>
    );
  }

  const session = place(list.all.filter((candidate) => !candidate.hidden))(
    agent,
  );

  const sessionName = session ? displayName(session.name) : agent.id;
  const host = hostOf(agent.host);

  const dir = session?.windows
    .flatMap((window) => window.panes)
    .find((pane) => pane.id === agent.pane)?.dir;

  const branch = session?.metadata.branch;

  function submit(event: FormEvent) {
    event.preventDefault();
    setSubmitting({ state: "busy" });

    const params = {
      model: model.trim() || undefined,
      effort: effort.trim() || undefined,
      agent: address ?? "",
      name: name.trim() || undefined,
      here: here || undefined,
      prompt: prompt.trim() || undefined,
    };

    run(
      store.call(Method.fork, params, madeSchema, WORKTREE_TIMEOUT_MS).pipe(
        Effect.match({
          onSuccess: (made) => open({ host, id: made.session }),
          onFailure: (error) =>
            setSubmitting({
              state: "failed",
              problem:
                error instanceof RpcError && error.code === ErrorCode.untrusted
                  ? `${error.message}; trust the repo first: muxsy repo trust`
                  : error.message,
            }),
        }),
      ),
    );
  }

  return (
    <div className={form.page}>
      <FeedbackDetails
        host={host}
        session={session?.id}
        pane={agent.pane}
        agent={agent.id}
        here={here}
      />
      <h1>
        Fork {agent.kind} in {sessionName}
      </h1>
      <p className={form.lead}>
        Copy the conversation to a new {agent.kind}. The original keeps running.{" "}
        {here
          ? "Both sessions share uncommitted changes."
          : "Uncommitted changes stay behind."}
      </p>
      <form className={form.form} onSubmit={(event) => void submit(event)}>
        <Field
          label="Name"
          note="Leave blank to use a name based on this session."
        >
          {({ id, describedBy }) => (
            <input
              id={id}
              aria-describedby={describedBy}
              value={name}
              autoComplete="off"
              spellCheck={false}
              placeholder={`${sessionName}-fork`}
              onChange={(event) =>
                setName(event.target.value.replace(/[\t\r\n]/g, ""))
              }
            />
          )}
        </Field>
        <fieldset className={form.field}>
          <legend>Where</legend>
          <div className={form.choice}>
            <label>
              <input
                type="radio"
                checked={!here}
                onChange={() => setHere(false)}
              />{" "}
              New worktree from {branch || "the current branch"}
            </label>
            <label>
              <input
                type="radio"
                checked={here}
                onChange={() => setHere(true)}
              />{" "}
              New session in {dir || "this directory"}
            </label>
          </div>
        </fieldset>
        <Field label="Model" note="Optional launch override">
          {({ id }) => (
            <input
              id={id}
              value={model}
              onChange={(e) => setModel(e.target.value)}
            />
          )}
        </Field>
        <Field label="Effort" note="Optional reasoning level">
          {({ id }) => (
            <input
              id={id}
              value={effort}
              onChange={(e) => setEffort(e.target.value)}
            />
          )}
        </Field>
        <Field
          label="Prompt"
          note="Optional: the fork's first message. Type / for skills. Enter forks; Shift and Enter starts a new line."
        >
          {({ id, describedBy }) => (
            <PromptInput
              id={id}
              describedBy={describedBy}
              value={prompt}
              onChange={setPrompt}
              target={{ agent: address }}
            />
          )}
        </Field>
        <div className={form.actions}>
          <button
            type="submit"
            className={form.submit}
            disabled={submitting.state === "busy"}
          >
            {submitting.state === "busy" ? "Forking…" : "Fork and open"}
          </button>
          <a className={form.cancel} href={href("inbox", address)}>
            Cancel
          </a>
        </div>
        {submitting.state === "failed" ? (
          <p className={form.problem} role="alert">
            {submitting.problem}
          </p>
        ) : null}
      </form>
    </div>
  );
}
