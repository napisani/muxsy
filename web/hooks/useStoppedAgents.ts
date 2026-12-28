import { Effect, Result } from "effect";
import {
  Freshness,
  LOCAL_HOST,
  Method,
  stoppedSchema,
  type SessionList,
  type StoppedAgent,
} from "../api/contracts.ts";
import { useDaemonStore } from "./useDaemon.ts";
import { usePoll } from "./usePoll.ts";

const REFRESH_MS = 10_000;

/** The hosts whose stopped agents a page can list: this one, and each peer reachable now. */
export function stoppedHosts(list: SessionList | undefined): string[] {
  return [
    LOCAL_HOST,
    ...(list?.host_states ?? [])
      .filter((peer) => peer.freshness === Freshness.live)
      .map((peer) => peer.name),
  ];
}

/** Stopped agents across hosts, newest first, and each host that could not be asked and why. */
export type StoppedAcross = {
  agents: StoppedAgent[];
  failed: { host: string; problem: string }[];
};

/** Each host's agents with no run; a host that does not answer is reported, not left out. */
export function useStoppedAgents(hosts: readonly string[], active: boolean) {
  const store = useDaemonStore();

  return usePoll(
    `stopped ${hosts.join(" ")}`,
    () =>
      Effect.forEach(
        hosts,
        (host) =>
          store
            .call(
              Method.stopped,
              { host: host === LOCAL_HOST ? undefined : host },
              stoppedSchema,
            )
            .pipe(
              Effect.map(({ agents }) =>
                agents.map((agent) => ({ ...agent, host })),
              ),
              Effect.result,
              Effect.map((read) => ({ host, read })),
            ),
        { concurrency: "unbounded" },
      ).pipe(
        Effect.map((reads): StoppedAcross => ({
          agents: reads
            .flatMap(({ read }) => (Result.isSuccess(read) ? read.success : []))
            .toSorted((a, b) => Date.parse(b.seen) - Date.parse(a.seen)),
          failed: reads.flatMap(({ host, read }) =>
            Result.isFailure(read)
              ? [{ host, problem: read.failure.message }]
              : [],
          ),
        })),
      ),
    REFRESH_MS,
    active,
  );
}
