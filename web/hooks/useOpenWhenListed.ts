import { useEffect, useState } from "react";
import { href } from "../app/route.ts";
import { sessionKey } from "../model/present.ts";
import { useDaemon } from "./useDaemon.ts";

// LISTED_WAIT_MS bounds the wait for a new session to reach the list, after
// which the page shows every session instead.
const LISTED_WAIT_MS = 10_000;

export type Made = { host: string; id: string };

// useOpenWhenListed opens a session a form made once the daemon lists it,
// as the picker switches to it: the call answers before the list changes.
export function useOpenWhenListed(): (made: Made) => void {
  const { list } = useDaemon();
  const [wanted, setWanted] = useState<Made>();
  useEffect(() => {
    if (!wanted) {
      return;
    }
    const found = list?.all.find((session) => session.host === wanted.host && session.id === wanted.id);
    if (found) {
      location.replace(href("sessions", sessionKey(found)));
      return;
    }
    const timer = setTimeout(() => location.replace(href("sessions")), LISTED_WAIT_MS);
    return () => clearTimeout(timer);
  }, [list, wanted]);
  return setWanted;
}
