import { Effect } from "effect";
import { useId, useRef, useState, type FormEvent } from "react";
import {
  ErrorCode,
  LOCAL_HOST,
  RpcError,
  madeSchema,
  type AgentModel,
} from "../../api/contracts.ts";
import { href } from "../../app/route.ts";
import { FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { hostCapabilities, hostOffline } from "../../model/capabilities.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { type Made, useOpenWhenListed } from "../../hooks/useOpenWhenListed.ts";
import form from "../../components/Form/Form.module.css";
import { Field } from "../../components/Form/Field.tsx";
import { HostField } from "../../components/Form/HostField.tsx";
import { PromptInput } from "../../components/PromptInput/PromptInput.tsx";
import {
  agentKindOf,
  effortsOf,
  emptyAnswers,
  fieldsOf,
  nameDefault,
  requestOf,
  tuningOf,
  type CreateAnswers,
  type HostChoices,
  reviewLabel,
} from "./createForm.ts";
import { useHostChoices, useModels } from "./useChoices.ts";

type Submitting =
  | { state: "idle" }
  | { state: "busy" }
  | { state: "failed"; problem: string; name?: boolean };

function RepoField({
  answers,
  choices,
  set,
}: {
  answers: CreateAnswers;
  choices: HostChoices;
  set: (change: Partial<CreateAnswers>) => void;
}) {
  let note = "Loading its repos…";

  if (choices.reposProblem) {
    note = `Could not list its repos: ${choices.reposProblem}`;
  } else if (choices.repos) {
    note = "A repo opens in its own session; home asks for a name.";
  }

  const missing =
    answers.repo && !choices.repos?.some((repo) => repo.root === answers.repo);

  return (
    <Field label="Where" note={note}>
      {({ id, describedBy }) => (
        <select
          id={id}
          aria-describedby={describedBy}
          value={answers.repo}
          onChange={(event) =>
            set({
              repo: event.target.value,
              worktree: false,
              startFrom: "default",
              source: "",
            })
          }
        >
          <option value="">~ (home)</option>
          {missing ? (
            <option value={answers.repo} disabled>
              {answers.repo} (unavailable)
            </option>
          ) : null}
          {choices.repos?.map((repo) => (
            <option key={repo.root} value={repo.root}>
              {repo.name}
            </option>
          ))}
        </select>
      )}
    </Field>
  );
}

function AgentFields({
  answers,
  choices,
  set,
  fields,
  models,
}: {
  models: readonly AgentModel[];
  answers: CreateAnswers;
  choices: HostChoices;
  set: (change: Partial<CreateAnswers>) => void;
  fields: readonly string[];
}) {
  const id = useId();
  const kind = agentKindOf(answers, choices);
  const tuning = tuningOf(answers, choices);
  const efforts = effortsOf(answers, choices, models);

  return (
    <>
      {fields.includes("agent") ? (
        <Field
          label="Agent"
          note={
            choices.agentsProblem
              ? `Could not list its agents: ${choices.agentsProblem}`
              : undefined
          }
        >
          {({ id: field, describedBy }) => (
            <select
              id={field}
              aria-describedby={describedBy}
              value={kind}
              onChange={(event) =>
                set({ agent: event.target.value, model: "", effort: "" })
              }
            >
              {kind && !choices.agents?.installed.includes(kind) ? (
                <option value={kind} disabled>
                  {kind} (unavailable)
                </option>
              ) : null}
              {(choices.agents?.installed ?? []).map((installed) => (
                <option key={installed} value={installed}>
                  {installed}
                  {installed === choices.agents?.default ? " (default)" : ""}
                </option>
              ))}
            </select>
          )}
        </Field>
      ) : null}
      {fields.includes("model") ? (
        <label className={form.field}>
          <span>Model</span>
          <input
            list={`${id}-models`}
            value={answers.model}
            placeholder={`default${tuning.model ? ` (${tuning.model})` : ""}`}
            onChange={(event) =>
              set({ model: event.target.value.trim(), effort: "" })
            }
          />
          <datalist id={`${id}-models`}>
            {models.map((model) => (
              <option key={model.id} value={model.id} />
            ))}
          </datalist>
          {answers.model &&
          models.length > 0 &&
          !models.some((model) => model.id === answers.model) ? (
            <small>
              This model isn’t listed on {answers.host}. Check the custom ID
              before creating.
            </small>
          ) : null}
        </label>
      ) : null}
      {fields.includes("model") && (efforts.length > 0 || answers.effort) ? (
        <label className={form.field}>
          <span>Effort</span>
          <select
            value={answers.effort}
            onChange={(event) => set({ effort: event.target.value })}
          >
            <option value="">
              default{tuning.effort ? ` (${tuning.effort})` : ""}
            </option>
            {answers.effort && !efforts.includes(answers.effort) ? (
              <option disabled value={answers.effort}>
                {answers.effort} (unavailable)
              </option>
            ) : null}
            {efforts.map((effort) => (
              <option key={effort} value={effort}>
                {effort}
              </option>
            ))}
          </select>
        </label>
      ) : null}
    </>
  );
}

function CheckoutFields({
  answers,
  set,
  showWorktree,
  review,
}: {
  answers: CreateAnswers;
  set: (change: Partial<CreateAnswers>) => void;
  showWorktree: boolean;
  /** What the repo's review host calls a review. */
  review?: string;
}) {
  return (
    <>
      {answers.repo ? (
        <label className={form.field}>
          <span>Start from</span>
          <select
            value={answers.startFrom}
            onChange={(event) => {
              const value = event.target.value;

              if (
                value === "default" ||
                value === "line" ||
                value === "review"
              ) {
                set({ startFrom: value, source: "" });
              }
            }}
          >
            <option value="default">Default</option>
            <option value="line">Branch</option>
            {review ? <option value="review">{review}</option> : null}
          </select>
        </label>
      ) : null}
      {answers.startFrom !== "default" ? (
        <Field
          label={answers.startFrom === "line" ? "Branch" : (review ?? "Review")}
          note={
            answers.startFrom === "line"
              ? "Branch name, e.g. release/2.x."
              : "Its number or address."
          }
        >
          {({ id, describedBy }) => (
            <input
              id={id}
              aria-describedby={describedBy}
              value={answers.source}
              autoComplete="off"
              spellCheck={false}
              autoCapitalize="none"
              onChange={(event) => set({ source: event.target.value })}
            />
          )}
        </Field>
      ) : null}
      {showWorktree ? (
        <fieldset className={form.field}>
          <legend>Open as</legend>
          <div className={form.choice}>
            <label>
              <input
                type="radio"
                name="open-as"
                checked={!answers.worktree}
                onChange={() => set({ worktree: false })}
              />{" "}
              New session
            </label>
            <label>
              <input
                type="radio"
                name="open-as"
                checked={answers.worktree}
                onChange={() => set({ worktree: true })}
              />{" "}
              New worktree
            </label>
          </div>
          {answers.startFrom !== "default" ? (
            <p className={form.note}>
              {answers.worktree
                ? "Branches off the source without tracking it."
                : "Reuses a matching checkout or creates an isolated worktree."}
            </p>
          ) : null}
        </fieldset>
      ) : null}
    </>
  );
}

// CreatePage is the picker's new-session form: a session at home or in a
// repo, or a new worktree of one, with an agent when a prompt is given. It
// opens the session it made.
export function CreatePage({
  host,
  cancelHref = href("sessions"),
  onCheckout,
}: {
  host?: string;
  cancelHref?: string;
  onCheckout: (made: Made, messages: string[]) => void;
}) {
  const [selected, select] = useState(host || LOCAL_HOST);

  const [drafts, setDrafts] = useState<ReadonlyMap<string, CreateAnswers>>(
    new Map(),
  );

  const entered = drafts.get(selected) ?? emptyAnswers(selected);

  return (
    <CreateForm
      key={selected}
      entered={entered}
      select={select}
      cancelHref={cancelHref}
      onCheckout={onCheckout}
      save={(next) => setDrafts((all) => new Map(all).set(selected, next))}
    />
  );
}

function availableAnswers(
  entered: CreateAnswers,
  policy: ReturnType<typeof hostCapabilities>,
) {
  const canPrompt =
    policy?.agent_launch !== false && policy?.agent_send !== false;

  const canManage = policy?.worktrees !== false;

  const answers: CreateAnswers = {
    ...entered,
    worktree: canManage && entered.worktree,
    startFrom: canManage ? entered.startFrom : "default",
    prompt: canPrompt ? entered.prompt : "",
  };

  return { answers, canPrompt, canManage };
}

function CreateForm({
  entered,
  select,
  cancelHref,
  onCheckout,
  save,
}: {
  entered: CreateAnswers;
  select: (host: string) => void;
  cancelHref: string;
  onCheckout: (made: Made, messages: string[]) => void;
  save: (next: CreateAnswers) => void;
}) {
  const store = useDaemonStore();
  const { list } = useDaemon();

  const hosts = [
    LOCAL_HOST,
    ...(list?.host_states.map((state) => state.name) ?? []),
  ];

  const offline = hostOffline(list, entered.host);
  const nameInput = useRef<HTMLInputElement>(null);

  const { answers, canPrompt, canManage } = availableAnswers(
    entered,
    hostCapabilities(list, entered.host),
  );

  const [submitting, setSubmitting] = useState<Submitting>({ state: "idle" });
  const available = useHostChoices(answers.host, !offline);

  const choices: HostChoices = offline
    ? { reposProblem: "host offline" }
    : available;

  const fields = fieldsOf(answers, choices, []);
  const unnamed = nameDefault(answers, choices);
  const kind = agentKindOf(answers, choices);

  const models = useModels(
    answers.host,
    kind,
    !offline && fields.includes("model"),
  );

  const nameError =
    submitting.state === "failed" && submitting.name
      ? submitting.problem
      : undefined;

  let nameNote = "Required for a session at home.";

  if (answers.worktree) {
    nameNote =
      "Required. Use the branch name. For example, feat/my-change opens as feat-my-change.";
  } else if (unnamed) {
    nameNote = `The session's name; left empty, it is ${unnamed}.`;
  }

  const open = useOpenWhenListed();

  function set(change: Partial<CreateAnswers>) {
    if (submitting.state === "failed") {
      setSubmitting({ state: "idle" });
    }

    save({ ...entered, ...change });
  }

  const run = useRunEffect();

  function submit(event: FormEvent) {
    event.preventDefault();

    if (offline || submitting.state === "busy") {
      return;
    }

    if (
      fields.includes("model") &&
      answers.effort &&
      !effortsOf(answers, choices, models).includes(answers.effort)
    ) {
      setSubmitting({
        state: "failed",
        problem: "Check the effort for this model or choose default.",
      });

      return;
    }

    const request = requestOf(answers, choices);

    if ("problem" in request) {
      setSubmitting({
        state: "failed",
        problem: request.problem,
        name: request.need === "name",
      });

      if (request.need === "name") {
        nameInput.current?.focus();
      }

      return;
    }

    setSubmitting({ state: "busy" });
    const { method, params, timeoutMs } = request.call;

    run(
      store.call(method, params, madeSchema, timeoutMs).pipe(
        Effect.match({
          onSuccess: (made) => {
            const session = { host: answers.host, id: made.session };

            if (answers.startFrom !== "default" && made.path) {
              onCheckout(session, [
                made.reused
                  ? `Reused checkout at ${made.path}`
                  : `Created worktree at ${made.path}`,
                ...made.warnings,
              ]);
            }

            open(session);
          },
          onFailure: (error) => {
            const problem =
              error instanceof RpcError && error.code === ErrorCode.untrusted
                ? `${error.message}; trust it first: muxsy repo trust${answers.host === LOCAL_HOST ? "" : ` --host ${answers.host}`} ${answers.repo}`
                : error.message;

            setSubmitting({ state: "failed", problem });
          },
        }),
      ),
    );
  }

  return (
    <div className={form.page}>
      <FeedbackDetails
        host={answers.host}
        offline={offline}
        submitting={submitting.state}
      />
      <h1>New session</h1>
      <p className={form.lead}>
        {canPrompt
          ? "Add a prompt to start an agent."
          : "This host does not accept a first prompt."}
      </p>
      <form className={form.form} onSubmit={(event) => void submit(event)}>
        <HostField
          className={form.field}
          list={list}
          hosts={hosts}
          host={answers.host}
          select={select}
          busy={submitting.state === "busy"}
          localLabel="this host"
        />
        <RepoField answers={answers} choices={choices} set={set} />
        {canManage ? (
          <CheckoutFields
            answers={answers}
            set={set}
            showWorktree={fields.includes("worktree")}
            review={reviewLabel(answers, choices)}
          />
        ) : null}
        <Field
          label="Name"
          note={
            nameError ? (
              <span role="alert" className={form.problem}>
                {nameError}
              </span>
            ) : (
              nameNote
            )
          }
        >
          {({ id, describedBy }) => (
            <input
              ref={nameInput}
              id={id}
              aria-invalid={Boolean(nameError)}
              aria-describedby={describedBy}
              value={answers.name}
              autoComplete="off"
              spellCheck={false}
              placeholder={answers.worktree ? "feat/my-change" : unnamed}
              onChange={(event) => set({ name: event.target.value })}
            />
          )}
        </Field>
        {canPrompt ? (
          <Field
            label="Prompt"
            note="Optional: the agent's first message. Type / for skills. Enter creates; Shift and Enter starts a new line."
          >
            {({ id, describedBy }) => (
              <PromptInput
                id={id}
                describedBy={describedBy}
                value={answers.prompt}
                onChange={(prompt) => set({ prompt })}
                target={
                  !offline && kind
                    ? { host: answers.host, kind, dir: answers.repo || "~" }
                    : undefined
                }
              />
            )}
          </Field>
        ) : null}
        {canPrompt ? (
          <AgentFields
            answers={answers}
            choices={choices}
            set={set}
            fields={fields}
            models={models}
          />
        ) : null}
        <div className={form.actions}>
          <button
            type="submit"
            className={form.submit}
            disabled={offline || submitting.state === "busy"}
          >
            {submitting.state === "busy" ? "Creating…" : "Create and open"}
          </button>
          <a className={form.cancel} href={cancelHref}>
            Cancel
          </a>
        </div>
        {submitting.state === "failed" && !nameError ? (
          <p className={form.problem} role="alert">
            {submitting.problem}
          </p>
        ) : null}
        {submitting.state === "busy" ? (
          <p className={form.note} role="status">
            A worktree's checkout and an agent's start can take a while.
          </p>
        ) : null}
      </form>
    </div>
  );
}
