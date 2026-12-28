import { Effect } from "effect";
import { useEffect, useState } from "react";
import {
  LOCAL_HOST,
  Method,
  agentKindsSchema,
  agentModelsSchema,
  reposSchema,
  type AgentModel,
} from "../../api/contracts.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import type { HostChoices } from "./createForm.ts";

// useHostChoices reads a host's repos and agents, each on its own, so a
// slow answer holds back only itself, once the host is connected.
export function useHostChoices(host: string, online: boolean): HostChoices {
  const store = useDaemonStore();
  const connected = useDaemon().connection.state === "live";
  const [choices, setChoices] = useState<HostChoices>({});
  useEffect(() => {
    if (!connected || !online) {
      return;
    }

    const on = host === LOCAL_HOST ? undefined : host;

    const merge = (found: HostChoices) =>
      setChoices((current) => ({ ...current, ...found }));

    return mountEffect(
      Effect.all(
        [
          store.call(Method.repos, { host: on }, reposSchema).pipe(
            Effect.match({
              onSuccess: ({ repos }) =>
                merge({ repos, reposProblem: undefined }),
              onFailure: ({ message }) =>
                merge({ repos: [], reposProblem: message }),
            }),
          ),
          store.call(Method.kinds, { host: on }, agentKindsSchema).pipe(
            Effect.match({
              onSuccess: (agents) =>
                merge({ agents, agentsProblem: undefined }),
              onFailure: ({ message }) =>
                merge({ agents: undefined, agentsProblem: message }),
            }),
          ),
        ],
        { concurrency: 2, discard: true },
      ),
    );
  }, [host, store, connected, online]);

  return choices;
}

// useModels reads the models an agent kind lists on a host, once asked.
export function useModels(
  host: string,
  kind: string,
  wanted: boolean,
): readonly AgentModel[] {
  const store = useDaemonStore();
  const connected = useDaemon().connection.state === "live";

  const [models, setModels] = useState<Record<string, readonly AgentModel[]>>(
    {},
  );

  const key = `${host}\u0000${kind}`;
  const known = key in models;
  useEffect(() => {
    if (!connected || !wanted || !kind || known) {
      return;
    }

    return mountEffect(
      store
        .call(
          Method.models,
          { host: host === LOCAL_HOST ? undefined : host, kind },
          agentModelsSchema,
        )
        .pipe(
          Effect.match({
            onSuccess: (listed) => listed.models,
            onFailure: () => [],
          }),
          Effect.map((listed) =>
            setModels((all) => ({ ...all, [key]: listed })),
          ),
        ),
    );
  }, [host, kind, key, known, store, wanted, connected]);

  return models[key] ?? [];
}
