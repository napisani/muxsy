import { LOCAL_HOST } from "../../api/contracts.ts";
import { useWidgetList } from "../../extensions/Widgets/useWidgets.ts";

/** Follows the widgets pinned to this host's Home. */
export function usePinnedWidgets() {
  return useWidgetList(LOCAL_HOST);
}
