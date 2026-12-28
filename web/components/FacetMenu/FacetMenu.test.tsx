import { Effect } from "effect";
import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it } from "bun:test";
import { ConnectionProblem } from "../../api/rpc.ts";
import { DaemonContext, type WebDaemon } from "../../hooks/useDaemon.ts";
import { useFacetView } from "../../hooks/useFacetView.ts";
import { facets } from "../../model/facet.ts";
import { list, session } from "../../model/fixtures.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { FacetChips } from "./FacetMenu.tsx";

function Chips() {
  const view = useFacetView("sessions");
  const rows = [session("web").facets ?? {}];

  return (
    <>
      <button type="button" onClick={() => view.toggle("category", "PR")}>
        Choose PR
      </button>
      <FacetChips
        rules={facets(list({ categories: ["Active", "PR"] }).facets)}
        rows={rows}
        view={view}
        without={["category"]}
        shown={0}
        total={1}
      />
    </>
  );
}

it("offers every choice in force for removal, and says when one was not remembered", async () => {
  const store: WebDaemon = new MockDaemon(0);

  render(
    <DaemonContext value={store}>
      <Chips />
    </DaemonContext>,
  );

  fireEvent.click(screen.getByRole("button", { name: "Choose PR" }));

  const chip = await screen.findByRole("button", {
    name: "Remove filter Category: PR",
  });

  expect(screen.queryByRole("alert")).toBeNull();

  store.setSetting = () =>
    Effect.fail(new ConnectionProblem({ message: "offline" }));
  fireEvent.click(chip);
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Could not remember this filter",
  );
});
