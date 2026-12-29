import { Freshness, LOCAL_HOST, type SessionList } from "../api/contracts.ts";

export function hostOffline(list: SessionList | undefined, host: string) {
  return (
    host !== LOCAL_HOST &&
    list?.host_states.find((peer) => peer.name === host)?.freshness !==
      Freshness.live
  );
}

export function hostCapabilities(list: SessionList | undefined, host: string) {
  return host === LOCAL_HOST
    ? list?.capabilities
    : list?.host_states.find((peer) => peer.name === host)?.capabilities;
}

/** Whether the page may stream this host's panes, rather than poll them. */
export function streamsTerminals(
  { terminals, list }: { terminals?: boolean; list?: SessionList },
  host: string,
): boolean {
  return (
    (host === LOCAL_HOST
      ? terminals
      : list?.host_states.find((peer) => peer.name === host)?.terminals) ===
    true
  );
}

export function anyHostAllows(
  list: SessionList | undefined,
  key: "agent_track" | "automations",
): boolean {
  return (
    list?.capabilities?.[key] !== false ||
    list.host_states.some((host) => host.capabilities?.[key] !== false)
  );
}
