import { lazy, Suspense, useState } from "react";
import { AnnotationDrafts } from "../components/Annotations/Drafts.tsx";
import type { Made } from "../hooks/useOpenWhenListed.ts";
import { anyHostAllows } from "../model/capabilities.ts";
import { sessionKey } from "../model/present.ts";
import { useDaemon } from "../hooks/useDaemon.ts";
import { AutomationsPage } from "../pages/automations/AutomationsPage.tsx";
import { HomePage } from "../pages/home/HomePage.tsx";
import { PageMount } from "../extensions/Mount.tsx";
import { ForkPage } from "../pages/fork/ForkPage.tsx";
import { InboxPage } from "../pages/inbox/InboxPage.tsx";
import { CreatePage } from "../pages/new/CreatePage.tsx";
import { PairPage } from "../pages/pair/PairPage.tsx";
import { SessionsPage } from "../pages/sessions/SessionsPage.tsx";
import { SettingsPage } from "../pages/settings/SettingsPage.tsx";
import { Feedback } from "./Feedback/Feedback.tsx";
import { AppShell } from "./AppShell.tsx";
import { href, useRoute, type Route } from "./route.ts";
import { RegistryContext } from "../extensions/registry.ts";
import {
  PluginReports,
  usePlugins,
  PluginReporter,
  usePluginReporter,
} from "../extensions/loader.ts";
import type { Plugin } from "../extensions/contracts.ts";
import sourcePlugins from "../plugins/bundled.ts";

import { usePluginInspection } from "../extensions/inspection.ts";

const PluginPreview = lazy(() => import("../preview/PluginPreview.tsx"));
const Widgets = lazy(() => import("../extensions/Widgets/Widgets.tsx"));

const bundled: readonly Plugin[] = [
  ...sourcePlugins,
  {
    id: "muxsy.widgets",
    sdk: 1,
    view: { title: "Widgets", render: Widgets },
  },
];

const SourceWorkspace = lazy(() => import("./SourceWorkspace.tsx"));

type CheckoutNotice = { session: Made; messages: string[] };

function listOf({ view, fromAgent }: Route) {
  if (view === "changes" || view === "files" || view === "extension") {
    return fromAgent ? "inbox" : "sessions";
  }

  return view;
}

function Page({
  route,
  notices,
  onCheckout,
}: {
  route: Route;
  notices?: string[];
  onCheckout: (session: Made, messages: string[]) => void;
}) {
  switch (route.view) {
    case "sessions":
      return (
        <SessionsPage
          selected={route.selected}
          window={route.window}
          pane={route.pane}
          checkoutNotices={notices}
        />
      );

    case "extension":
    case "files":
    case "changes": {
      const section = {
        id: route.extension ?? `muxsy.${route.view}`,
        view: (
          <Suspense fallback={<p role="status">Loading {route.view}…</p>}>
            <SourceWorkspace route={route} />
          </Suspense>
        ),
      };

      return route.fromAgent ? (
        <InboxPage selected={route.fromAgent} section={section} />
      ) : (
        <SessionsPage
          selected={route.selected}
          pane={route.pane}
          section={section}
        />
      );
    }

    case "automations":
      return <AutomationsPage selected={route.selected} />;
    case "home":
      return <HomePage />;
    case "page":
      return (
        <PageMount id={route.selected ?? ""} model={{ back: href("home") }} />
      );
    case "settings":
      return <SettingsPage />;
    case "new":
      return (
        <CreatePage
          host={route.selected}
          cancelHref={route.cancelHref}
          onCheckout={onCheckout}
        />
      );
    case "fork":
      return <ForkPage address={route.selected} />;
    default:
      return <InboxPage selected={route.selected} />;
  }
}

function Workspace() {
  const { list } = useDaemon();
  const requested = useRoute();

  const route: Route =
    requested.view === "inbox" && !anyHostAllows(list, "agent_track")
      ? { view: "sessions" }
      : requested;

  const [notice, setNotice] = useState<CheckoutNotice>();

  const selected =
    route.view === "sessions" &&
    list?.all.find((session) => sessionKey(session) === route.selected);

  const messages =
    selected &&
    notice?.session.id === selected.id &&
    notice.session.host === selected.host
      ? notice.messages
      : undefined;

  return (
    <Feedback route={route}>
      <AppShell
        view={route.view}
        within={listOf(route)}
        page={route.view === "page" ? route.selected : undefined}
        inboxDetail={route.view === "inbox" && route.selected !== undefined}
      >
        <Page
          route={route}
          notices={messages}
          onCheckout={(session, messages) => setNotice({ session, messages })}
        />
      </AppShell>
    </Feedback>
  );
}

export function App() {
  const { connection } = useDaemon();

  const preview =
    new URLSearchParams(location.search).get("preview") || undefined;

  const { registration, reports, loaded } = usePlugins(
    bundled,
    connection.state === "live",
    preview,
  );

  const plugin = loaded.find((item) => item.plugin.id === preview)?.plugin;
  usePluginInspection(reports, Boolean(preview));
  const reportPlugin = usePluginReporter(reports);

  if (!registration.ok) {
    return <p role="alert">{registration.problem}</p>;
  }

  // Re-pairing must not unmount live drafts. Fixture drafts belong to the mock queue instead.
  let content = (
    <AnnotationDrafts>
      {connection.state === "unpaired" ? <PairPage /> : <Workspace />}
    </AnnotationDrafts>
  );

  if (preview && connection.state !== "unpaired") {
    content = plugin ? (
      <Suspense fallback={<p role="status">Opening preview…</p>}>
        <PluginPreview key={reports[0]?.loaded} plugin={plugin}>
          <AnnotationDrafts>
            <Workspace />
          </AnnotationDrafts>
        </PluginPreview>
      </Suspense>
    ) : (
      <p role="status">
        {reports[0]?.problem || "Waiting for " + preview + " to load."}{" "}
        <a href="/#/settings">Exit preview</a>
      </p>
    );
  }

  return (
    <PluginReports value={reports}>
      <PluginReporter value={reportPlugin}>
        {loaded.map(({ active, css }) =>
          css ? <style key={active}>{css}</style> : null,
        )}
        <RegistryContext value={registration.registry}>
          {content}
        </RegistryContext>
      </PluginReporter>
    </PluginReports>
  );
}
