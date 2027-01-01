import type { Widget } from "../../api/contracts.ts";
import { useChoice } from "../../hooks/useChoice.ts";
import { hiddenWidgets } from "../../model/choices.ts";

export function useChatWidget(item?: Widget) {
  const hidden = useChoice(hiddenWidgets);

  if (!item) {
    return undefined;
  }

  const records = new Map(Object.entries(hidden.value));
  const isHidden = records.get(item.id) === item.revision;
  records.delete(item.id);

  if (!isHidden) {
    records.set(item.id, item.revision);
  }

  return {
    isHidden,
    toggle: hidden.save(Object.fromEntries([...records].slice(-50))),
  };
}
