import { act, fireEvent, render } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import type { Automation } from "../../../api/contracts.ts";
import { DaemonStore } from "../../../api/daemonStore.ts";
import { href } from "../../../app/route.ts";
import { DaemonContext } from "../../../hooks/useDaemon.ts";
import { AutomationDetail } from "./AutomationDetail.tsx";

it("does not close another automation when a removal finishes after navigation", async () => {
  const store = new DaemonStore();
  const removal = Promise.withResolvers<null>();
  const call = vi.spyOn(store, "call").mockReturnValue(removal.promise);
  const automation: Automation = {
    address: "box/review", host: "box", name: "review", source: "runtime", creator: { kind: "person" },
    cap: 6, missed: "skip", timeout: "60s",
  };
  location.hash = href("automations", automation.address);
  const page = render(<DaemonContext value={store}><AutomationDetail automation={automation} now={0} onChanged={() => {}} /></DaemonContext>);
  fireEvent.click(page.getByRole("button", { name: "Remove…" }));
  fireEvent.click(page.getByRole("button", { name: /^Remove$/ }));
  expect(call).toHaveBeenCalledOnce();
  expect(call.mock.calls[0]?.slice(0, 2)).toEqual(["automation.remove", { automation: "box/review" }]);
  page.unmount();
  const destination = href("automations", "peer/review");
  location.hash = destination;
  await act(async () => { removal.resolve(null); await removal.promise; });
  expect(location.hash).toBe(destination);
});
