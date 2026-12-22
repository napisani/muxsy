import { lazy, Suspense, useState } from "react";
import { AnnotationDrafts } from "../components/Annotations/Drafts.tsx";
import type { Made } from "../hooks/useOpenWhenListed.ts";
import { anyHostAllows } from "../model/capabilities.ts";
import { sessionKey } from "../model/present.ts";
import { useDaemon } from "../hooks/useDaemon.ts";
import { AutomationsPage } from "../pages/automations/AutomationsPage.tsx";
import { ForkPage } from "../pages/fork/ForkPage.tsx";
import { InboxPage } from "../pages/inbox/InboxPage.tsx";
import { CreatePage } from "../pages/new/CreatePage.tsx";
import { PairPage } from "../pages/pair/PairPage.tsx";
import { SessionsPage } from "../pages/sessions/SessionsPage.tsx";
import { SettingsPage } from "../pages/settings/SettingsPage.tsx";
import { Feedback } from "./Feedback/Feedback.tsx";
import { AppShell } from "./AppShell.tsx";
import { useRoute, type Route } from "./route.ts";

const ChangesPage = lazy(() => import("../pages/changes/ChangesPage.tsx"));

type CheckoutNotice = { session: Made; messages: string[] };

function Page({ route, notices, onCheckout }: { route: Route; notices?: string[]; onCheckout: (session: Made, messages: string[]) => void }) {
  switch (route.view) {
    case "sessions":
      return <SessionsPage selected={route.selected} window={route.window} pane={route.pane} checkoutNotices={notices} />;
    case "files":
    case "changes":
      return <Suspense fallback={<p role="status">Loading {route.view}…</p>}><ChangesPage route={route} /></Suspense>;
    case "automations":
      return <AutomationsPage selected={route.selected} />;
    case "settings":
      return <SettingsPage />;
    case "new":
      return <CreatePage host={route.selected} cancelHref={route.cancelHref} onCheckout={onCheckout} />;
    case "fork":
      return <ForkPage address={route.selected} />;
    default:
      return <InboxPage selected={route.selected} />;
  }
}

export function App() {
  const { connection, list } = useDaemon();
  const requested = useRoute();
  const route: Route = requested.view === "inbox" && !anyHostAllows(list, "agent_track") ? { view: "sessions" } : requested;
  const [notice, setNotice] = useState<CheckoutNotice>();
  const selected = route.view === "sessions" && list?.all.find((session) => sessionKey(session) === route.selected);
  const messages = selected && notice?.session.id === selected.id && notice.session.host === selected.host ? notice.messages : undefined;

  return (
    <AnnotationDrafts>
      {connection.state === "unpaired" ? <PairPage /> : (
        <Feedback route={route}>
          <AppShell view={route.view} inboxDetail={route.view === "inbox" && route.selected !== undefined}>
            <Page route={route} notices={messages} onCheckout={(session, messages) => setNotice({ session, messages })} />
          </AppShell>
        </Feedback>
      )}
    </AnnotationDrafts>
  );
}
