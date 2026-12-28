import { Method } from "../api/rpc-methods.ts";
import {
  emptyAnswers,
  fieldsOf,
  type HostChoices,
  requestOf,
} from "../pages/new/createForm.ts";

let repo = false;
let branch = false;
let worktree = false;
let prompt = false;
let unavailable = false;

export function fill(
  inRepo: boolean,
  withBranch: boolean,
  newTree: boolean,
  withPrompt: boolean,
  missingAgent: boolean,
) {
  repo = inRepo;
  branch = withBranch;
  worktree = newTree;
  prompt = withPrompt;
  unavailable = missingAgent;
}

export function ACallMatchesVisibleFieldsAndNeverFallsBackToAnotherAgent(): boolean {
  const choices: HostChoices = {
    repos: [{ name: "fixture", root: "/code/fixture" }],
    agents: {
      default: "pi",
      installed: ["pi"],
      options: [{ kind: "pi", efforts: ["high"], model: "fixture" }],
    },
  };

  const answer = {
    ...emptyAnswers("local"),
    repo: repo ? "/code/fixture" : "",
    name: "demo",
    worktree,
    startFrom: branch ? "branch" : "default",
    source: "topic",
    prompt: prompt ? "Review" : " ",
    agent: unavailable ? "missing" : "",
  } satisfies ReturnType<typeof emptyAnswers>;

  const fields = fieldsOf(answer, choices, []);
  const request = requestOf(answer, choices);

  if (
    fields.includes("source") !== (repo && branch) ||
    fields.includes("agent") !== prompt
  ) {
    return false;
  }

  if (prompt && unavailable) {
    return "need" in request && request.need === "agent";
  }

  if (!("call" in request)) {
    return false;
  }

  if (repo && worktree) {
    return request.call.method === Method.worktree;
  }

  if (repo && branch) {
    return request.call.method === Method.openRepo;
  }

  return (
    request.call.method === (prompt ? Method.spawn : Method.create) &&
    request.call.params.host === undefined
  );
}
