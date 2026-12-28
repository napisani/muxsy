import { useAtomRef } from "@effect/atom-react";
import { useEffect } from "react";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useAnnotationDrafts } from "../Annotations/draftContext.ts";

/** What an agent has yet to take, oldest first, followed while mounted. */
export function useQueue(address: string | undefined) {
  const { queue } = useAnnotationDrafts();
  const queues = useAtomRef(queue.state);

  useEffect(() => {
    if (!address) {
      return;
    }

    const release = queue.watch(address);
    const stop = mountEffect(queue.read(address));

    return () => {
      release();
      stop();
    };
  }, [address, queue]);

  return address ? (queues.get(address) ?? []) : [];
}
