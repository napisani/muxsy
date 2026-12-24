import { DESKTOP, useMediaQuery } from "../hooks/useWide.ts";
import { AlongsideButton, ReplyAside } from "../components/Source/ReplyAside.tsx";
import { alongsideAgent } from "../components/Source/alongside.ts";
import type { ViewProps } from "../extensions/contracts.ts";
import { Activity, useState } from "react";
import { Reply } from "../components/AgentPanel/Reply.tsx";
import { Queue, Undelivered } from "../components/Queue/Queue.tsx";
import { AnnotationWorkspace } from "../components/Annotations/AnnotationWorkspace.tsx";
import { annotatedMessage } from "../components/Annotations/annotation.ts";
import { useAnnotationDrafts, type Draft } from "../components/Annotations/draftContext.ts";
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
    const status = delivery.state === "failed" ? delivery.problem : "This draft is not available to send here.";

    return <div key={address} className={styles.recovery}>
      <p role="status">{status}</p>
      <details>
        <summary>Recover draft for {address}</summary>
        <textarea aria-label={`Unsent message for ${address}`} rows={5} readOnly value={annotatedMessage(text, annotations)} />
      </details>
    </div>;
  });
}

/** What was written for this pane and has nowhere to go from here. */
function Unsent({ source: { session, target, recipient, recovery } }: { source: Extract<ResolvedSource, { kind: "ready" }> }) {
  return <>
    <RecoverDrafts entries={recovery} />
    <Undelivered host={session.host} pane={target.pane} except={recipient.kind === "none" ? undefined : recipient.address} />
  </>;
}

function ExtensionPage({ id, model }: { id: string; model: ViewProps }) {
  const { views } = useRegistry();
  const view = views.get(id);
  const wide = useMediaQuery(DESKTOP);
  const alongside = alongsideAgent(model.alongside, wide, model.address);

  if (!view) {
    return <ViewMount id={id} model={model} />;
  }

  return <div className={sourceStyles.review} data-alongside={Boolean(alongside)}>
    <header className={sourceStyles.toolbar}>
      <a className={sourceStyles.button} href={model.back}>Back</a>
      <h1 className={styles.heading}>{view.title}</h1>
      <AlongsideButton shown={model.alongside} wide={wide} agent={model.address} />
      <FeedbackButton compactOnly />
    </header>
    <div className={sourceStyles.workspace}>
      <ReplyAside agent={alongside} name={model.session.name} view={view.title} />
      <div className={styles.extension}><ViewMount id={id} model={model} /></div>
    </div>
  </div>;
}

function SourceViews({ source, route }: { source: Extract<ResolvedSource, { kind: "ready" }>; route: Route }) {
  const { session, target, recipient, back } = source;
  const run = recipient.kind === "none" ? undefined : recipient;
  const { views } = useRegistry();
  const files = route.view === "files";
  const extension = route.view === "extension";
  const [fileRoute, setFileRoute] = useState<Route>();
  const [showSession, setShowSession] = useState(false);
  const alongside = { on: showSession, toggle: () => setShowSession(!showSession) };

  if (files && fileRoute !== route) {
    setFileRoute(route);
  }

  const filesHref = views.has("muxsy.files") ? sourceHref("files", target, fileRoute?.path, fileRoute?.line) : undefined;
  const shared = { session, target, address: run?.address, back, alongside, filesHref };

  const body = <>
    <Activity mode={route.view === "changes" ? "visible" : "hidden"}>
      <ViewMount id="muxsy.changes" model={{ ...shared, route: route.view === "changes" ? route : {} }} />
    </Activity>
    {fileRoute ? <Activity mode={files ? "visible" : "hidden"}>
      <ViewMount id="muxsy.files" model={{ ...shared, route: fileRoute }} />
    </Activity> : null}
    {extension ? <ExtensionPage id={route.extension ?? ""} model={{ ...shared, route }} /> : null}
  </>;

  const composer = run && run.kind !== "readOnly" ? <div className={styles.composer}>
    <Queue address={run.address} />
    {run.kind === "asking"
      ? <p className={styles.waiting}><span>Answer before sending annotations.</span><a href={href("inbox", run.address)}>Answer agent</a></p>
      : <Reply address={run.address} agent={run.agent} waiting={false} />}
  </div> : null;

  return <div className={styles.page}>
    <FeedbackDetails host={session.host} session={session.id} pane={target.pane} agent={run?.agent.id} />
    <Unsent source={source} />
    {run && composer
      ? <AnnotationWorkspace key={run.address} address={run.address} composer={composer}>{body}</AnnotationWorkspace>
      : body}
  </div>;
}

export default function SourceWorkspace({ route }: { route: Route }) {
  const { list } = useDaemon();
  const { drafts } = useAnnotationDrafts();
  const source = resolveSource(route, list, drafts);

  switch (source.kind) {
    case "loading":
      return <><FeedbackButton compactOnly /><p role="status">Reading sessions…</p></>;
    case "unavailable":
      return <div>
        <FeedbackButton compactOnly />
        <FeedbackDetails host={source.session?.host} session={source.session?.id} loading="unavailable" />
        <p className={sourceStyles.note}>The session or pane is unavailable. <a href={href("sessions")}>Back to Sessions</a></p>
        <RecoverDrafts entries={source.recovery} />
      </div>;
    case "unknownComparison":
      return <div>
        <FeedbackButton compactOnly />
        <FeedbackDetails host={source.session.host} session={source.session.id} pane={source.pane} comparison="unknown" />
        <p role="status">Unknown comparison. <a href={source.worktree}>Open Worktree</a></p>
      </div>;
    case "ready":
      return <SourceViews key={JSON.stringify([source.target.session, source.target.pane, source.target.fromAgent])} route={route} source={source} />;
  }
}
