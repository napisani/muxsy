import { fireEvent, render } from "@testing-library/react";
import { Effect } from "effect";
import { useState } from "react";
import { expect, it } from "bun:test";
import { AnnotationDrafts } from "../components/Annotations/Drafts.tsx";
import { DaemonContext } from "../hooks/useDaemon.ts";
import { MockDaemon } from "../preview/MockDaemon.ts";
import {
  Method,
  sessionPreviewSchema,
  useAnnotationDrafts,
  useDaemon,
  useDaemonStore,
  useRunEffect,
} from "./sdk.ts";

/** What a plugin writes with nothing but the SDK. */
function Tool() {
  const { list } = useDaemon();
  const store = useDaemonStore();
  const { drafts, editText } = useAnnotationDrafts();
  const run = useRunEffect();
  const [screen, show] = useState("");

  return (
    <>
      <p>{list?.all.length} sessions</p>
      <button
        type="button"
        onClick={() =>
          run(
            store
              .call(
                Method.preview,
                { host: "local", session: "s-shell", pane: "%shell" },
                sessionPreviewSchema,
              )
              .pipe(
                Effect.match({
                  onSuccess: ({ pane }) => show(`Read ${pane}`),
                  onFailure: ({ message }) => show(message),
                }),
              ),
          )
        }
      >
        Read
      </button>
      <button type="button" onClick={() => editText("release", "Ship it")}>
        Draft
      </button>
      <p>{screen}</p>
      <p>{drafts.get("release")?.text}</p>
    </>
  );
}

it("gives a plugin live state, any daemon call and the unsent message", async () => {
  const view = render(
    <DaemonContext value={new MockDaemon(0)}>
      <AnnotationDrafts>
        <Tool />
      </AnnotationDrafts>
    </DaemonContext>,
  );

  expect(view.getByText("7 sessions")).toBeTruthy();
  fireEvent.click(view.getByText("Read"));
  expect(await view.findByText(/^Read %/)).toBeTruthy();
  fireEvent.click(view.getByText("Draft"));
  expect(view.getByText("Ship it")).toBeTruthy();
});
