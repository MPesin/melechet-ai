import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  createBrowserRouter,
  createRoutesFromElements,
  Link,
  Navigate,
  Outlet,
  Route,
  RouterProvider,
  useNavigate,
} from "react-router-dom";
import { api, errorMessage, SIGNED_OUT_EVENT } from "./api/client";
import type { User } from "./api/types";
import { ConfirmProvider } from "./components/Confirm";
import { Layout } from "./components/Layout";
import { Empty, ErrorNote, Loading } from "./components/ui";
import { AgentPage } from "./pages/AgentPage";
import { FleetPage } from "./pages/FleetPage";
import { ProjectPage } from "./pages/ProjectPage";
import { NewProjectPage, ProjectsPage } from "./pages/ProjectsPage";
import { SchedulePage } from "./pages/SchedulePage";
import { ScheduleRunPage } from "./pages/ScheduleRunPage";
import { SchedulesPage } from "./pages/SchedulesPage";
import { TicketPage } from "./pages/TicketPage";
import { PublicFilePage, SharedWithMeFilePage } from "./pages/SharedFilePage";
import { SettingsPage } from "./pages/SettingsPage";
import { EmailLinkPage, SignInPage } from "./pages/SignInPage";
import { AdminPage } from "./components/Accounts";
import { SharedWithMePage } from "./components/Sharing";
import { TutorialPage, TutorialsPage } from "./pages/TutorialsPage";
import { UsagePage } from "./pages/UsagePage";
import { browserTimeZone, setDisplayTimeZone } from "./lib/format";

type Session =
  | { state: "loading" }
  | { state: "signed-out" }
  | { state: "error"; message: string }
  | { state: "signed-in"; user: User };

const SessionContext = createContext<{ session: Session; reload: () => void } | null>(null);

function useSession() {
  const s = useContext(SessionContext);
  if (!s) throw new Error("useSession outside App");
  return s;
}

/** The signed-in person, for pages under the session gate. */
function useUser(): User {
  const { session } = useSession();
  if (session.state !== "signed-in") throw new Error("useUser outside the session gate");
  return session.user;
}

/**
 * One data router (pages may hold a navigation with useBlocker while they
 * have unsaved input). An email link's pages and a shared link's answer
 * whether or not someone is signed in; everything else is behind the session gate.
 */
const router = createBrowserRouter(
  createRoutesFromElements(
    <>
      <Route path="account/welcome" element={<EmailLinkRoute />} />
      <Route path="account/reset" element={<EmailLinkRoute />} />
      <Route path="s/:token" element={<PublicFilePage />} />
      <Route element={<SessionGate />}>
        <Route element={<LayoutRoute />}>
          <Route index element={<ProjectsPage />} />
          <Route path="projects" element={<Navigate to="/" replace />} />
          <Route path="projects/new" element={<NewProjectPage />} />
          <Route path="projects/:id" element={<ProjectPage />} />
          <Route path="tickets/:id/*" element={<TicketPage />} />
          <Route path="fleet" element={<FleetPage />} />
          <Route path="fleet/agents/:slug" element={<AgentPage />} />
          <Route path="usage" element={<UsagePage />} />
          <Route path="schedules" element={<SchedulesPage />} />
          <Route path="schedules/:id" element={<SchedulePage />} />
          <Route path="schedule-runs/:id" element={<ScheduleRunPage />} />
          <Route path="tutorials" element={<TutorialsPage />} />
          <Route path="tutorials/:id" element={<TutorialPage />} />
          <Route path="settings" element={<SettingsRoute />} />
          <Route path="shared" element={<SharedWithMePage />} />
          <Route path="shared/:id" element={<SharedWithMeFilePage />} />
          <Route path="admin" element={<AdminRoute />} />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Route>
    </>,
  ),
);

export function App() {
  const [session, setSession] = useState<Session>({ state: "loading" });

  const reload = useCallback(() => {
    setSession({ state: "loading" });
    api.me().then(
      async (user) => {
        if (!user) return setSession({ state: "signed-out" });
        // First visit: adopt this browser's timezone, so agents and reports
        // use the user's clock instead of the server's. It can be changed in Settings.
        if (!user.timezone) user = await api.setTimezone(browserTimeZone()).catch(() => user!);
        setDisplayTimeZone(user.timezone);
        setSession({ state: "signed-in", user });
      },
      (e) => setSession({ state: "error", message: errorMessage(e) }),
    );
  }, []);

  useEffect(reload, [reload]);

  // Any API call answering 401 means the session has ended.
  useEffect(() => {
    const onSignedOut = () => setSession({ state: "signed-out" });
    window.addEventListener(SIGNED_OUT_EVENT, onSignedOut);
    return () => window.removeEventListener(SIGNED_OUT_EVENT, onSignedOut);
  }, []);

  const value = useMemo(() => ({ session, reload }), [session, reload]);
  return (
    <SessionContext.Provider value={value}>
      <ConfirmProvider>
        <RouterProvider router={router} />
      </ConfirmProvider>
    </SessionContext.Provider>
  );
}

/** Signed in: the page asked for. Otherwise the first page, at the same address. */
function SessionGate() {
  const { t } = useTranslation();
  const { session, reload } = useSession();
  if (session.state === "loading") {
    return (
      <div className="splash">
        <Loading />
      </div>
    );
  }
  if (session.state === "error") {
    return (
      <div className="splash">
        <div className="splash-card">
          <h1>{t("app.name")}</h1>
          <ErrorNote message={session.message} onRetry={reload} />
        </div>
      </div>
    );
  }
  if (session.state === "signed-out") return <SignInPage onSignedIn={reload} />;
  return <Outlet />;
}

function EmailLinkRoute() {
  const { reload } = useSession();
  const navigate = useNavigate();
  return (
    <EmailLinkPage
      onDone={() => {
        navigate("/", { replace: true });
        reload();
      }}
    />
  );
}

function LayoutRoute() {
  return <Layout user={useUser()} />;
}

function SettingsRoute() {
  return <SettingsPage user={useUser()} />;
}

function AdminRoute() {
  return <AdminPage user={useUser()} />;
}

function NotFound() {
  const { t } = useTranslation();
  return (
    <div className="page">
      <h1 className="sr-only">{t("notFound.title")}</h1>
      <Empty title={t("notFound.title")}>
        <Link to="/">{t("notFound.backToProjects")}</Link>
      </Empty>
    </div>
  );
}
