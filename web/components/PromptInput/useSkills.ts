import { Effect } from "effect";
import { useEffect, useState } from "react";
import {
  agentSkillsSchema,
  Method,
  type AgentSkill,
} from "../../api/contracts.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";

export type SkillTarget =
  { agent: string } | { host: string; kind: string; dir: string };

type SkillListing =
  | { key: string; state: "ready"; skills: readonly AgentSkill[] }
  | { key: string; state: "unavailable" };

const visibleSkills = 5;

export function matchingSkills(
  skills: readonly AgentSkill[],
  query: string,
): readonly AgentSkill[] {
  if (!query) {
    return skills.slice(0, visibleSkills);
  }

  const lower = query.toLowerCase();
  const exact: AgentSkill[] = [];
  const prefixes: AgentSkill[] = [];
  const other: AgentSkill[] = [];

  for (const skill of skills) {
    const name = skill.name.toLowerCase();

    if (name === lower) {
      exact.push(skill);
    } else if (name.startsWith(lower)) {
      prefixes.push(skill);
    } else if (name.includes(lower)) {
      other.push(skill);
    }
  }

  return exact.concat(prefixes, other).slice(0, visibleSkills);
}

export function useSkills(target: SkillTarget | undefined, active: boolean) {
  const store = useDaemonStore();
  const agent = target && "agent" in target ? target.agent : undefined;
  const host = target && "host" in target ? target.host : undefined;
  const kind = target && "kind" in target ? target.kind : undefined;
  const dir = target && "dir" in target ? target.dir : undefined;
  const key = JSON.stringify([agent, host, kind, dir]);
  const [listing, setListing] = useState<SkillListing>();
  const current = listing?.key === key ? listing : undefined;
  const needed = active && (agent !== undefined || Boolean(kind)) && !current;
  useEffect(() => {
    if (!needed) {
      return;
    }

    return mountEffect(
      store
        .call(Method.skills, { agent, host, kind, dir }, agentSkillsSchema)
        .pipe(
          Effect.match({
            onSuccess: ({ skills }) =>
              setListing({ key, state: "ready", skills }),
            onFailure: () => setListing({ key, state: "unavailable" }),
          }),
        ),
    );
  }, [store, needed, key, agent, host, kind, dir]);

  function clearFailure() {
    if (current?.state === "unavailable") {
      setListing(undefined);
    }
  }

  return { listing: current, clearFailure };
}
