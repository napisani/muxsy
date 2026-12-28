import { DESKTOP, TABLET, useMediaQuery } from "../hooks/useWide.ts";
import { useAlongside } from "../components/SessionHeader/useAlongside.ts";
import { ReplyAside } from "../components/Source/ReplyAside.tsx";
import type { ViewProps } from "../extensions/contracts.ts";
import { Activity, useLayoutEffect, useRef, useState } from "react";
import { Reply } from "../components/AgentPanel/Reply.tsx";
import { Queue, Undelivered } from "../components/Queue/Queue.tsx";
import { AnnotationWorkspace } from "../components/Annotations/AnnotationWorkspace.tsx";
import { annotatedMessage } from "../components/Annotations/annotation.ts";
import {
  useAnnotationDrafts,
  type Draft,
} from "../components/Annotations/draftContext.ts";
import { useDaemon } from "../hooks/useDaemon.ts";
import { ViewMount } from "../extensions/Mount.tsx";
import { useRegistry } from "../extensions/registry.ts";
import sourceStyles from "../components/Source/Source.module.css";
import styles from "./SourceWorkspace.module.css";
import { FeedbackButton, FeedbackDetails } from "./Feedback/Feedback.tsx";
import { href, sourceHref, type Route } from "./route.ts";
import { resolveSource, type ResolvedSource } from "./sourceTarget.ts";

function RecoverDrafts({ entries }: { entries: readonly [string, Draft][] }) {
  return entries.map(([address, { delivery, text, annotations }]) => {
    const status =
      delivery.state === "failed"
        ? delivery.problem
        : "This draft is not available to send here.";

    return (
      <div key={address} className={styles.recovery}>
        <p role="status">{status}</p>
        <details>
          <summary>Recover draft for {address}</summary>
          <textarea
            aria-label={`Unsent message for ${address}`}
            rows={5}
            readOnly
            value={annotatedMessage(text, annotations)}
          />
        </details>
      </div>
    );
  });
}

/** What was written for this pane and has nowhere to go from here. */
function Unsent({
  source: { session, target, recipient, recovery },
}: {
  source: Extract<ResolvedSource, { kind: "ready" }>;
}) {
  return (
    <>
      <RecoverDrafts entries={recovery} />
      <Undelivered
        host={session.host}
        pane={target.pane}
        except={recipient.kind === "none" ? undefined : recipient.address}
      />
    </>
  );
}

/** On a small screen a plugin's view has the page to itself, so it needs a way back and a name. */
function ExtensionPage({ id, model }: { id: string; model: ViewProps }) {
  const { views } = useRegistry();
  const view = views.get(id);
  const compact = !useMediaQuery(TABLET);

  return (
    <div className={sourceStyles.review}>
      {compact && view ? (
        <header className={sourceStyles.toolbar}>
          <a className={sourceStyles.button} href={model.back}>
            Back
          </a>
          <h1 className={styles.heading}>{view.title}</h1>
          <FeedbackButton compactOnly />
        </header>
      ) : null}
      <div className={styles.extension}>
        <ViewMount id={id} model={model} />
      </div>
    </div>
  );
}

/** The agent to show beside the view, once the person asked for it on a screen with room. */
function useAlongsideAgent(session: string, address: string | undefined) {
  const { on } = useAlongside(session);
  const room = useMediaQuery(DESKTOP);

  return on && room ? address : undefined;
}

/** Whether an element has room for a list and two columns of code. taken is the share of it something else has. */
function useRoom(taken: number) {
  const element = useRef<HTMLDivElement>(null);
  const [rems, setRems] = useState(0);

  useLayoutEffect(() => {
    const node = element.current;

    if (!node) {
      return;
    }

    const measure = () =>
      setRems(
        Math.floor(
          node.clientWidth /
            parseFloat(getComputedStyle(document.documentElement).fontSize),
        ),
      );

    const observer = new ResizeObserver(measure);
    measure();
    observer.observe(node);

    return () => observer.disconnect();
  }, []);

  return { element, wide: rems * (1 - taken) >= 56 };
}

type Recipient = Extract<
  Extract<ResolvedSource, { kind: "ready" }>["recipient"],
  { address: string }
>;

function Composer({ run }: { run: Recipient }) {
  return (
    <div className={styles.composer}>
      <Queue address={run.address} />
      {run.kind === "asking" ? (
        <p className={styles.waiting}>
          <span>Answer before sending annotations.</span>
          <a href={href("inbox", run.address)}>Answer agent</a>
        </p>
      ) : (
        <Reply address={run.address} agent={run.agent} waiting={false} />
      )}
    </div>
  );
}

/** The last route to a file. The Files tab names none: coming from another view, it returns to the one that was open. */
function useFileRoute(route: Route) {
  const [seen, setSeen] = useState<Route>();
  const [fileRoute, setFileRoute] = useState<Route>();

  if (seen !== route) {
    setSeen(route);

    if (
      route.view === "files" &&
      (route.path || !fileRoute || seen?.view === "files")
    ) {
      setFileRoute(route);
    }
  }

  return fileRoute;
}

function SourceViews({
  source,
  route,
}: {
  source: Extract<ResolvedSource, { kind: "ready" }>;
  route: Route;
}) {
  const { session, target, recipient, back } = source;
  const run = recipient.kind === "none" ? undefined : recipient;
  const { views } = useRegistry();
  const files = route.view === "files";
  const extension = route.view === "extension";
  const fileRoute = useFileRoute(route);
  const alongside = useAlongsideAgent(target.session, run?.address);
  const { element, wide } = useRoom(alongside ? 0.28 : 0);

  const filesHref = views.has("muxsy.files")
    ? sourceHref("files", target, fileRoute?.path, fileRoute?.line)
    : undefined;

  const shared = {
    session,
    target,
    address: run?.address,
    back,
    wide,
    filesHref,
  };

  const body = (
    <div className={styles.body} data-alongside={Boolean(alongside)}>
      {alongside ? <ReplyAside agent={alongside} /> : null}
      <div className={styles.view}>
        <Activity mode={route.view === "changes" ? "visible" : "hidden"}>
          <ViewMount
            id="muxsy.changes"
            model={{ ...shared, route: route.view === "changes" ? route : {} }}
          />
        </Activity>
        {fileRoute ? (
          <Activity mode={files ? "visible" : "hidden"}>
            <ViewMount
              id="muxsy.files"
              model={{ ...shared, route: fileRoute }}
            />
          </Activity>
        ) : null}
        {extension ? (
          <ExtensionPage
            id={route.extension ?? ""}
            model={{ ...shared, route }}
          />
        ) : null}
      </div>
    </div>
  );

  return (
    <div className={styles.page} ref={element}>
      <FeedbackDetails
        host={session.host}
        session={session.id}
        pane={target.pane}
        agent={run?.agent.id}
        alongside={Boolean(alongside)}
      />
      <Unsent source={source} />
      {run && run.kind !== "readOnly" ? (
        <AnnotationWorkspace
          key={run.address}
          address={run.address}
          session={target.session}
          composer={<Composer run={run} />}
        >
          {body}
        </AnnotationWorkspace>
      ) : (
        body
      )}
    </div>
  );
}

export default function SourceWorkspace({ route }: { route: Route }) {
  const { list } = useDaemon();
  const { drafts } = useAnnotationDrafts();
  const source = resolveSource(route, list, drafts);

  switch (source.kind) {
    case "loading":
      return (
        <>
          <FeedbackButton compactOnly />
          <p role="status">Reading sessions…</p>
        </>
      );
    case "unavailable":
      return (
        <div>
          <FeedbackButton compactOnly />
          <FeedbackDetails
            host={source.session?.host}
            session={source.session?.id}
            loading="unavailable"
          />
          <p className={sourceStyles.note}>
            The session or pane is unavailable.{" "}
            <a href={href("sessions")}>Back to Sessions</a>
          </p>
          <RecoverDrafts entries={source.recovery} />
        </div>
      );
    case "unknownComparison":
      return (
        <div>
          <FeedbackButton compactOnly />
          <FeedbackDetails
            host={source.session.host}
            session={source.session.id}
            pane={source.pane}
            comparison="unknown"
          />
          <p role="status">
            Unknown comparison. <a href={source.worktree}>Open Worktree</a>
          </p>
        </div>
      );
    case "ready":
      return (
        <SourceViews
          key={JSON.stringify([
            source.target.session,
            source.target.pane,
            source.target.fromAgent,
          ])}
          route={route}
          source={source}
        />
      );
  }
}
