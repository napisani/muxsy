// The new-session form's rules, as the picker's create form has them
// (core.CreateForm): which fields show once earlier answers need them, and
// which call the answers make.
import type { AgentKinds, AgentModel, Repo } from "../../api/contracts.ts";
import {
  LIFECYCLE_TIMEOUT_MS,
  LOCAL_HOST,
  Method,
  WORKTREE_TIMEOUT_MS,
} from "../../api/rpc-methods.ts";
import type { JsonValue } from "../../api/rpc.ts";

// HostChoices are what one host offers the form, each list once it arrived.
export type HostChoices = {
  repos?: readonly Repo[];
  reposProblem?: string;
  agents?: AgentKinds;
  agentsProblem?: string;
};

// CreateAnswers are the form's answers. repo is a repo's root, empty for the
// host's home directory; agent, model and effort are empty for the defaults.
export type StartFrom = "default" | "line" | "review";

export type CreateAnswers = {
  host: string;
  repo: string;
  worktree: boolean;
  startFrom: StartFrom;
  source: string;
  name: string;
  prompt: string;
  agent: string;
  model: string;
  effort: string;
};

export type Field =
  | "host"
  | "repo"
  | "start"
  | "source"
  | "worktree"
  | "name"
  | "prompt"
  | "agent"
  | "model"
  | "effort";

export function emptyAnswers(host: string): CreateAnswers {
  return {
    host,
    repo: "",
    worktree: false,
    startFrom: "default",
    source: "",
    name: "",
    prompt: "",
    agent: "",
    model: "",
    effort: "",
  };
}

// agentKindOf is the agent the form starts: the chosen one, else the host's
// default.
export function agentKindOf(
  answers: CreateAnswers,
  choices: HostChoices,
): string {
  return answers.agent || choices.agents?.default || "";
}

// Tuning is what a host's init.lua sets for an agent kind, and the efforts
// the kind takes.
export type Tuning = {
  fixed: boolean;
  model: string;
  effort: string;
  efforts: readonly string[];
};

// tuningOf is what the host's init.lua sets for the chosen agent.
export function tuningOf(answers: CreateAnswers, choices: HostChoices): Tuning {
  const kind = agentKindOf(answers, choices);

  const options = choices.agents?.options.find(
    (option) => option.kind === kind,
  );

  return {
    fixed: options?.fixed_model ?? false,
    model: options?.model ?? "",
    effort: options?.effort ?? "",
    efforts: options?.efforts ?? [],
  };
}

// effortsOf are what the model the agent starts on takes, the chosen one or
// else init.lua's: as its listing says, else the agent's own.
export function effortsOf(
  answers: CreateAnswers,
  choices: HostChoices,
  models: readonly AgentModel[],
): readonly string[] {
  const tuning = tuningOf(answers, choices);
  const model = answers.model || tuning.model;

  return (
    models.find((listed) => listed.id === model)?.efforts ?? tuning.efforts
  );
}

export function fieldsOf(
  answers: CreateAnswers,
  choices: HostChoices,
  models: readonly AgentModel[],
): Field[] {
  const fields: Field[] = ["host", "repo"];

  if (answers.repo) {
    fields.push("start");

    if (answers.startFrom !== "default") {
      fields.push("source");
    }

    fields.push("worktree");
  }

  fields.push("name", "prompt");
  const prompted = answers.prompt.trim() !== "";

  if (prompted) {
    fields.push("agent");
  }

  if (
    prompted &&
    agentKindOf(answers, choices) &&
    !tuningOf(answers, choices).fixed
  ) {
    fields.push("model");

    if (effortsOf(answers, choices, models).length > 0) {
      fields.push("effort");
    }
  }

  return fields;
}

// CreateCall is the call a form makes, and how long it may take.
export type CreateCall = {
  method: string;
  params: Record<string, JsonValue | undefined>;
  timeoutMs: number;
};

// Need is what a form still needs before it can make a session.
export type Need = "name" | "agent" | "source" | "repo";

export type CreateRequest =
  { call: CreateCall } | { problem: string; need: Need };

/** The default session name at a repo's root. Other locations require a name. */
export function nameDefault(
  answers: CreateAnswers,
  choices: HostChoices,
): string {
  return answers.worktree
    ? ""
    : (choices.repos?.find((repo) => repo.root === answers.repo)?.name ?? "");
}

// Start is what every call needs of the answers: the host, the agent, and
// the agent's own fields, undefined to leave them out of the call.
type Start = {
  host: string | undefined;
  kind: string;
  agent: { prompt?: string; model?: string; effort?: string };
};

// sessionCall makes a session at dir, or starts an agent in a new one when
// there is a prompt.
function sessionCall(
  start: Start,
  named: { name: string; unique?: boolean },
  dir: string,
): CreateCall {
  return start.agent.prompt
    ? {
        method: Method.spawn,
        params: {
          host: start.host,
          kind: start.kind,
          ...named,
          dir,
          ...start.agent,
        },
        timeoutMs: WORKTREE_TIMEOUT_MS,
      }
    : {
        method: Method.create,
        params: { host: start.host, ...named, dir },
        timeoutMs: LIFECYCLE_TIMEOUT_MS,
      };
}

type CheckoutSource = { line: string } | { review: string };

function worktreeCall(
  start: Start,
  root: string,
  name: string,
  source?: CheckoutSource,
): CreateCall {
  return {
    method: Method.worktree,
    params: {
      host: start.host,
      dir: root,
      start: source
        ? { derive: { line: name, source } }
        : { new: { line: name } },
      open_if_exists: source ? undefined : true,
      agent: start.agent.prompt ? start.kind : undefined,
      ...start.agent,
    },
    timeoutMs: WORKTREE_TIMEOUT_MS,
  };
}

function startOf(
  answers: CreateAnswers,
  choices: HostChoices,
  prompt: string,
): Start {
  return {
    host: answers.host === LOCAL_HOST ? undefined : answers.host,
    kind: agentKindOf(answers, choices),
    agent: prompt
      ? {
          prompt,
          ...(!tuningOf(answers, choices).fixed && {
            model: answers.model || undefined,
            effort: answers.effort || undefined,
          }),
        }
      : {},
  };
}

// requestOf turns the answers into a call, or says what is missing.
export function requestOf(
  answers: CreateAnswers,
  choices: HostChoices,
): CreateRequest {
  const prompt = answers.prompt.trim();

  const start = startOf(answers, choices, prompt);

  if (
    prompt &&
    answers.agent &&
    !choices.agents?.installed.includes(answers.agent)
  ) {
    return {
      problem: "Check the available agents on this host.",
      need: "agent",
    };
  }

  if (prompt && !start.kind) {
    return {
      problem: choices.agentsProblem
        ? `The host has no agent to start: ${choices.agentsProblem}`
        : "The host has no agent to start.",
      need: "agent",
    };
  }

  const repo = choices.repos?.find(
    (candidate) => candidate.root === answers.repo,
  );

  const name = answers.name.trim();

  if (answers.repo && repo === undefined) {
    return {
      problem:
        "Check the repository on this host or choose a different location.",
      need: "repo",
    };
  }

  if (!repo) {
    return name
      ? { call: sessionCall(start, { name }, "~") }
      : { problem: "Type a session name.", need: "name" };
  }

  if (answers.startFrom !== "default") {
    return sourceRequest(answers, start, repo, name);
  }

  if (answers.worktree) {
    return name
      ? { call: worktreeCall(start, repo.root, name) }
      : { problem: "Type a worktree name.", need: "name" };
  }

  // Unnamed, a root session takes its repo's name, or the first free -N of it.
  return {
    call: sessionCall(
      start,
      name ? { name } : { name: repo.name, unique: true },
      repo.root,
    ),
  };
}

function sourceRequest(
  answers: CreateAnswers,
  start: Start,
  repo: Repo,
  name: string,
): CreateRequest {
  const text = answers.source.trim();

  if (!text) {
    return {
      problem:
        answers.startFrom === "line"
          ? "Type a branch name."
          : "Type the review's number or address.",
      need: "source",
    };
  }

  const source =
    answers.startFrom === "line" ? { line: text } : { review: text };

  if (answers.worktree) {
    return name
      ? { call: worktreeCall(start, repo.root, name, source) }
      : { problem: "Type a worktree name.", need: "name" };
  }

  return {
    call: {
      method: Method.openRepo,
      params: {
        host: start.host,
        dir: repo.root,
        source,
        name: name || repo.name,
        agent: start.agent.prompt ? start.kind : undefined,
        ...start.agent,
      },
      timeoutMs: WORKTREE_TIMEOUT_MS,
    },
  };
}

/** What the chosen repo's review host calls a review, as a label. */
export function reviewLabel(
  answers: CreateAnswers,
  choices: HostChoices,
): string | undefined {
  const noun = choices.repos?.find(
    ({ root }) => root === answers.repo,
  )?.review_noun;

  return noun ? noun.charAt(0).toUpperCase() + noun.slice(1) : undefined;
}
