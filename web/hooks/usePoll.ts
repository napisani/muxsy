import { useEffect, useEffectEvent, useState } from "react";

export type Polled<T> =
  | { state: "loading" }
  | { state: "error"; problem: string }
  | { state: "ready"; data: T };

type Held<T> = { key: string; polled: Polled<T> };

// usePoll reads with read every intervalMs while active, starting over when
// key, what it reads, changes. A read that fails keeps the last good data
// shown only until the next one answers.
export function usePoll<T>(key: string, read: () => Promise<T>, intervalMs: number, active = true): Polled<T> {
  const [held, setHeld] = useState<Held<T>>({ key, polled: { state: "loading" } });
  const onRead = useEffectEvent(read);
  useEffect(() => {
    if (!active) {
      return;
    }
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function poll() {
      try {
        const data = await onRead();
        if (!stopped) {
          setHeld({ key, polled: { state: "ready", data } });
        }
      } catch (error) {
        if (!stopped) {
          setHeld({ key, polled: { state: "error", problem: error instanceof Error ? error.message : String(error) } });
        }
      } finally {
        if (!stopped) {
          timer = setTimeout(poll, intervalMs);
        }
      }
    }
    void poll();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [key, intervalMs, active]);
  return held.key === key && active ? held.polled : { state: "loading" };
}
