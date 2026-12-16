import { useId, useState, type FormEvent } from "react";
import { ErrorCode, LOCAL_HOST, RpcError, madeSchema } from "../../api/contracts.ts";
import { href } from "../../app/route.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { type Made, useOpenWhenListed } from "../../hooks/useOpenWhenListed.ts";
import form from "../../components/Form/Form.module.css";
import { Field } from "../../components/Form/Field.tsx";
import { PromptInput } from "../../components/PromptInput/PromptInput.tsx";
import { agentKindOf, effortsOf, emptyAnswers, fieldsOf, nameDefault, requestOf, tuningOf, type CreateAnswers, type HostChoices } from "./createForm.ts";
import { useHostChoices, useModels } from "./useChoices.ts";

type Submitting = { state: "idle" } | { state: "busy" } | { state: "failed"; problem: string };


function RepoField({ answers, choices, set }: { answers: CreateAnswers; choices: HostChoices; set: (change: Partial<CreateAnswers>) => void }) {
  let note = "Loading its repos…";
  if (choices.reposProblem) {
    note = `Could not list its repos: ${choices.reposProblem}`;
  } else if (choices.repos) {
    note = "A repo opens in its own session; home asks for a name.";
  }
  return (
    <Field label="Where" note={note}>
      {({ id, describedBy }) => (
        <select id={id} aria-describedby={describedBy} value={answers.repo} onChange={(event) => set({ repo: event.target.value, worktree: false, startFrom: "default", source: "" })}>
          <option value="">~ (home)</option>
          {choices.repos?.map((repo) => <option key={repo.root} value={repo.root}>{repo.name}</option>)}
        </select>
      )}
    </Field>
  );
}

function AgentFields({ answers, choices, set, fields }: {
  answers: CreateAnswers;
  choices: HostChoices;
  set: (change: Partial<CreateAnswers>) => void;
  fields: readonly string[];
}) {
  const id = useId();
  const kind = agentKindOf(answers, choices);
  const models = useModels(answers.host, kind, fields.includes("model"));
  const tuning = tuningOf(answers, choices);
  const efforts = effortsOf(answers, choices, models);
  return (
    <>
      {fields.includes("agent")
        ? (
          <Field label="Agent" note={choices.agentsProblem ? `Could not list its agents: ${choices.agentsProblem}` : undefined}>
            {({ id: field, describedBy }) => (
              <select id={field} aria-describedby={describedBy} value={kind} onChange={(event) => set({ agent: event.target.value, model: "", effort: "" })}>
                {(choices.agents?.installed ?? []).map((installed) => (
                  <option key={installed} value={installed}>{installed}{installed === choices.agents?.default ? " (default)" : ""}</option>
                ))}
              </select>
            )}
          </Field>
        )
        : null}
      {fields.includes("model")
        ? (
          <label className={form.field}>
            <span>Model</span>
            <input list={`${id}-models`} value={answers.model} placeholder={`default${tuning.model ? ` (${tuning.model})` : ""}`} onChange={(event) => set({ model: event.target.value.trim(), effort: "" })} />
            <datalist id={`${id}-models`}>
              {models.map((model) => <option key={model.id} value={model.id} />)}
            </datalist>
          </label>
        )
        : null}
      {fields.includes("model") && efforts.length > 0
        ? (
          <label className={form.field}>
            <span>Effort</span>
            <select value={answers.effort} onChange={(event) => set({ effort: event.target.value })}>
              <option value="">default{tuning.effort ? ` (${tuning.effort})` : ""}</option>
              {efforts.map((effort) => <option key={effort} value={effort}>{effort}</option>)}
            </select>
          </label>
        )
        : null}
    </>
  );
}

function CheckoutFields({ answers, set, showWorktree }: { answers: CreateAnswers; set: (change: Partial<CreateAnswers>) => void; showWorktree: boolean }) {
  return <>
    {answers.repo ? (
      <label className={form.field}>
        <span>Start from</span>
        <select value={answers.startFrom} onChange={(event) => {
          const value = event.target.value;
          if (value === "default" || value === "branch" || value === "pull_request") {
            set({ startFrom: value, source: "" });
          }
        }}>
          <option value="default">Default</option>
          <option value="branch">Branch</option>
          <option value="pull_request">Pull request</option>
        </select>
      </label>
    ) : null}
    {answers.startFrom !== "default" ? (
      <Field label={answers.startFrom === "branch" ? "Branch" : "Pull request"} note={answers.startFrom === "branch" ? "Branch name, e.g. release/2.x." : "PR number or GitHub URL."}>
        {({ id, describedBy }) => (
          <input id={id} aria-describedby={describedBy} value={answers.source} autoComplete="off" spellCheck={false} autoCapitalize="none" onChange={(event) => set({ source: event.target.value })} />
        )}
      </Field>
    ) : null}
    {showWorktree
      ? (
        <fieldset className={form.field}>
          <legend>Open as</legend>
          <div className={form.choice}>
            <label><input type="radio" name="open-as" checked={!answers.worktree} onChange={() => set({ worktree: false })} /> New session</label>
            <label><input type="radio" name="open-as" checked={answers.worktree} onChange={() => set({ worktree: true })} /> New worktree</label>
          </div>
          {answers.startFrom !== "default" ? <p className={form.note}>{answers.worktree ? "Branches off the source without tracking it." : "Reuses a matching checkout or creates an isolated worktree."}</p> : null}
        </fieldset>
      )
      : null}
  </>;
}

// CreatePage is the picker's new-session form: a session at home or in a
// repo, or a new worktree of one, with an agent when a prompt is given. It
// opens the session it made.
export function CreatePage({ host, cancelHref = href("sessions"), onCheckout }: { host?: string; cancelHref?: string; onCheckout: (made: Made, messages: string[]) => void }) {
  const store = useDaemonStore();
  const { list } = useDaemon();
  const hosts = [LOCAL_HOST, ...(list?.host_states.map((state) => state.name) ?? [])];
  const [entered, setAnswers] = useState(() => emptyAnswers(host && hosts.includes(host) ? host : LOCAL_HOST));
  const policy = hostCapabilities(list, entered.host);
  const canPrompt = policy?.agent_launch !== false && policy?.agent_send !== false;
  const canManage = policy?.worktrees !== false;
  const answers: CreateAnswers = {
    ...entered,
    worktree: canManage && entered.worktree,
    startFrom: canManage ? entered.startFrom : "default",
    prompt: canPrompt ? entered.prompt : "",
  };
  const [submitting, setSubmitting] = useState<Submitting>({ state: "idle" });
  const choices = useHostChoices(answers.host);
  const fields = fieldsOf(answers, choices, []);
  const unnamed = nameDefault(answers, choices);
  const kind = agentKindOf(answers, choices);
  let nameNote = "The session's name.";
  if (answers.worktree) {
    nameNote = "Use the branch name. For example, feat/my-change opens as feat-my-change.";
  } else if (unnamed) {
    nameNote = `The session's name; left empty, it is ${unnamed}.`;
  }
  const open = useOpenWhenListed();
  const set = (change: Partial<CreateAnswers>) => setAnswers((current) => ({ ...current, ...change }));

  async function submit(event: FormEvent) {
    event.preventDefault();
    const request = requestOf(answers, choices);
    if ("problem" in request) {
      setSubmitting({ state: "failed", problem: request.problem });
      return;
    }
    setSubmitting({ state: "busy" });
    try {
      const made = await store.call(request.call.method, request.call.params, madeSchema, request.call.timeoutMs);
      const session = { host: answers.host, id: made.session };
      if (answers.startFrom !== "default" && made.path) {
        onCheckout(session, [made.reused ? `Reused checkout at ${made.path}` : `Created worktree at ${made.path}`, ...made.warnings]);
      }
      open(session);
    } catch (error) {
      let problem = error instanceof Error ? error.message : String(error);
      if (error instanceof RpcError && error.code === ErrorCode.untrusted) {
        problem += `; trust it first: muxsy repo trust${answers.host === LOCAL_HOST ? "" : ` --host ${answers.host}`} ${answers.repo}`;
      }
      setSubmitting({ state: "failed", problem });
    }
  }

  return (
    <div className={form.page}>
      <h1>New session</h1>
      <p className={form.lead}>As the picker's new form makes one: {canPrompt ? "give a prompt to start an agent in it." : "this host does not accept a first prompt."}</p>
      <form className={form.form} onSubmit={(event) => void submit(event)}>
        <label className={form.field}>
          <span>Host</span>
          <select value={answers.host} onChange={(event) => setAnswers(emptyAnswers(event.target.value))}>
            {hosts.map((name) => <option key={name} value={name}>{name === LOCAL_HOST ? "this host" : name}</option>)}
          </select>
        </label>
        <RepoField answers={answers} choices={choices} set={set} />
        {canManage ? <CheckoutFields answers={answers} set={set} showWorktree={fields.includes("worktree")} /> : null}
        <Field label="Name" note={nameNote}>
          {({ id, describedBy }) => (
            <input id={id} aria-describedby={describedBy} value={answers.name} autoComplete="off" spellCheck={false} placeholder={answers.worktree ? "feat/my-change" : unnamed} onChange={(event) => set({ name: event.target.value })} />
          )}
        </Field>
        {canPrompt ? <Field label="Prompt" note="Optional: the agent's first message. Type / for skills. Enter creates; Shift and Enter starts a new line.">
          {({ id, describedBy }) => (
            <PromptInput id={id} describedBy={describedBy} value={answers.prompt} onChange={(prompt) => set({ prompt })} target={kind ? { host: answers.host, kind, dir: answers.repo || "~" } : undefined} />
          )}
        </Field> : null}
        {canPrompt ? <AgentFields answers={answers} choices={choices} set={set} fields={fields} /> : null}
        <div className={form.actions}>
          <button type="submit" className={form.submit} disabled={submitting.state === "busy"}>
            {submitting.state === "busy" ? "Creating…" : "Create and open"}
          </button>
          <a className={form.cancel} href={cancelHref}>Cancel</a>
        </div>
        {submitting.state === "failed" ? <p className={form.problem} role="alert">{submitting.problem}</p> : null}
        {submitting.state === "busy" ? <p className={form.note} role="status">A worktree's checkout and an agent's start can take a while.</p> : null}
      </form>
    </div>
  );
}
