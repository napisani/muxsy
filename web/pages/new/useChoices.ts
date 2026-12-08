import { useEffect, useState } from "react";
import { LOCAL_HOST, Method, agentKindsSchema, agentModelsSchema, reposSchema, type AgentModel } from "../../api/contracts.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import type { HostChoices } from "./createForm.ts";

function problemOf(error: Error | string): string {
  return error instanceof Error ? error.message : error;
}

// useHostChoices reads a host's repos and agents, each on its own, so a
// slow answer holds back only itself, once the page is connected; a host
// asked before is kept.
export function useHostChoices(host: string): HostChoices {
  const store = useDaemonStore();
  const connected = useDaemon().connection.state === "live";
  const [choices, setChoices] = useState<Record<string, HostChoices>>({});
  useEffect(() => {
    if (!connected) {
      return;
    }
    let live = true;
    const on = host === LOCAL_HOST ? undefined : host;
    const merge = (found: HostChoices) => {
      if (live) {
        setChoices((all) => ({ ...all, [host]: { ...all[host], ...found } }));
      }
    };
    store.call(Method.repos, { host: on }, reposSchema).then(
      (repos) => merge({ repos: repos.repos }),
      (error: Error) => merge({ repos: [], reposProblem: problemOf(error) }),
    );
    store.call(Method.kinds, { host: on }, agentKindsSchema).then(
      (agents) => merge({ agents }),
      (error: Error) => merge({ agentsProblem: problemOf(error) }),
    );
    return () => {
      live = false;
    };
  }, [host, store, connected]);
  return choices[host] ?? {};
}

// useModels reads the models an agent kind lists on a host, once asked.
export function useModels(host: string, kind: string, wanted: boolean): AgentModel[] {
  const store = useDaemonStore();
  const connected = useDaemon().connection.state === "live";
  const [models, setModels] = useState<Record<string, AgentModel[]>>({});
  const key = `${host}\u0000${kind}`;
  const known = key in models;
  useEffect(() => {
    if (!connected || !wanted || !kind || known) {
      return;
    }
    let live = true;
    store.call(Method.models, { host: host === LOCAL_HOST ? undefined : host, kind }, agentModelsSchema).then(
      (listed) => live && setModels((all) => ({ ...all, [key]: listed.models })),
      () => live && setModels((all) => ({ ...all, [key]: [] })),
    );
    return () => {
      live = false;
    };
  }, [host, kind, key, known, store, wanted, connected]);
  return models[key] ?? [];
}
