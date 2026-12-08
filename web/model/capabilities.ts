import { LOCAL_HOST, type SessionList } from "../api/contracts.ts";

export function hostCapabilities(list: SessionList | undefined, host: string) {
  return host === LOCAL_HOST
    ? list?.capabilities
    : list?.host_states.find((peer) => peer.name === host)?.capabilities;
}

export function anyHostAllows(list: SessionList | undefined, key: "agent_track" | "automations"): boolean {
  return list?.capabilities?.[key] !== false || list.host_states.some((host) => host.capabilities?.[key] !== false);
}
