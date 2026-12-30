import { render } from "@testing-library/react";
import { expect, it } from "bun:test";
import type { Agent } from "../../api/contracts.ts";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { AgentState } from "../../model/present.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { Conversation } from "./Conversation.tsx";

it("keeps the turns before and says that the agent works before its record has the next one", async () => {
  const daemon = new MockDaemon(0);

  const resting = daemon.snapshotRef.value.list?.agents.find(
    ({ state }) => state === AgentState.settled,
  );

  if (!resting) {
    throw new Error("The preview has no agent at rest.");
  }

  const view = (state: Agent["state"]) => (
    <DaemonContext value={daemon}>
      <Conversation
        agent={{ ...resting, state }}
        address={resting.id}
        annotates={false}
        empty={null}
        instead={(problem) => <p>{problem}</p>}
      />
    </DaemonContext>
  );

  const page = render(view(AgentState.settled));
  const said = await page.findAllByRole("article");
  expect(page.queryByText("Working")).toBeNull();

  page.rerender(view(AgentState.working));
  expect(page.getByText("Working")).toBeTruthy();
  expect(page.getAllByRole("article")).toHaveLength(said.length);
});
