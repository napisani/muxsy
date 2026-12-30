import { Effect, FiberSet, Option, Schema } from "effect";
import {
  BrowserClient,
  takePairCode,
  type SessionList,
} from "../api/client.ts";
import { Method } from "../api/contracts.ts";
import { ConnectionProblem } from "../api/rpc.ts";

const readTitle = Schema.decodeUnknownOption(Schema.NonEmptyString);

function showSessions(rows: HTMLElement, list: SessionList) {
  const labels = list.all
    .flatMap((session) => {
      if (session.hidden) {
        return [];
      }

      const name =
        session.host && session.host !== "local"
          ? `${session.host}/${session.name}`
          : session.name;

      return [session.freshness > 0 ? `${name} (offline)` : name];
    })
    .sort();

  rows.replaceChildren(
    ...(labels.length ? labels : ["No sessions to show."]).map((name) => {
      const item = document.createElement("li");

      item.textContent = name;

      return item;
    }),
  );
}

const board = Effect.gen(function* () {
  const status = document.querySelector("#status");
  const form = document.querySelector("#pair");
  const input = document.querySelector("#code");
  const title = document.querySelector("#title");
  const rows = document.querySelector("#sessions");

  if (
    !status ||
    !(form instanceof HTMLFormElement) ||
    !(input instanceof HTMLInputElement) ||
    !title ||
    !(rows instanceof HTMLElement)
  ) {
    return yield* Effect.die(
      new Error("The session board markup is incomplete."),
    );
  }

  const client = new BrowserClient(
    {
      storageKey: "muxsy.example.session-board.pairing",
      update(update) {
        switch (update.kind) {
          case "unpaired":
            form.hidden = false;
            rows.replaceChildren();
            status.textContent = update.refused
              ? "Pairing expired or revoked. Get a new link with muxsy web session-board."
              : "Open a link from muxsy web session-board, or enter its pairing code.";
            break;
          case "connecting":
            form.hidden = true;
            status.textContent = "Connecting to Muxsy…";
            break;
          case "offline":
            status.textContent = `Disconnected; retrying… ${update.problem}`;
            break;
          case "connected":
            status.textContent = "Connected";
            showSessions(rows, update.list);
            break;
          case "sessions":
            showSessions(rows, update.list);
            break;
        }
      },
    },
    ({ rpc, hello }) =>
      Effect.gen(function* () {
        if (hello.protocol.major !== 6) {
          return yield* new ConnectionProblem({
            message: "This page needs Muxsy protocol 6.x.",
          });
        }

        const config = yield* rpc.callEffect(
          Method.uiConfig,
          { ui: "session-board" },
          Schema.JsonObject,
        );

        title.textContent = Option.getOrElse(
          readTitle(config.title),
          () => "Session board",
        );
      }),
  );

  const run = yield* FiberSet.makeRuntime<never, void, never>();

  const pair = Effect.fnUntraced(function* (code: string) {
    form.hidden = true;
    status.textContent = "Pairing with Muxsy…";
    yield* client.pairEffect(code).pipe(
      Effect.catch(({ message }) =>
        Effect.sync(() => {
          status.textContent = `Could not pair. Get a fresh link with muxsy web session-board. ${message}`;
          form.hidden = false;
        }),
      ),
    );
  });

  const submit = (event: Event) => {
    event.preventDefault();
    run(pair(input.value.trim()));
    input.value = "";
  };

  form.addEventListener("submit", submit);
  yield* Effect.addFinalizer(() =>
    client
      .dispose()
      .pipe(
        Effect.ensuring(
          Effect.sync(() => form.removeEventListener("submit", submit)),
        ),
      ),
  );
  const code = takePairCode();

  if (code) {
    run(pair(code));
  } else {
    yield* client.startEffect;
  }

  yield* Effect.callback<void>((resume) => {
    const hide = (event: PageTransitionEvent) => {
      if (!event.persisted) {
        window.removeEventListener("pagehide", hide);
        resume(Effect.void);
      }
    };

    window.addEventListener("pagehide", hide);

    return Effect.sync(() => window.removeEventListener("pagehide", hide));
  });
});

Effect.runFork(Effect.scoped(board));
