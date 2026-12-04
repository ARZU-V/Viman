import { createBrowserRouter, RouterProvider, Outlet, Navigate, useLocation } from "react-router-dom";
import { Header } from "./components/common/Header";
import { NavHeader } from "./components/common/NavHeader";
import { ThemeModal } from "./components/ThemeModal";
import { DeployCenter, ToastProvider } from "./components/DeployCenter";
import { ThemeProvider } from "./theme/ThemeContext";
import { Overview } from "./pages/Overview";
import { Deployments } from "./pages/Deployments";
import { Infrastructure } from "./pages/Infrastructure";
import { Observability } from "./pages/Observability";
import { Projects } from "./pages/Projects";
import { Build } from "./pages/Build";
import { Settings } from "./pages/Settings";
import { Assistant } from "./components/Assistant";
import { AuthGate } from "./components/AuthGate";

function Layout() {
  const { pathname } = useLocation();
  return (
    <ToastProvider>
      <Header />
      <NavHeader />
      {/* key on the path so each page replays its entrance animation */}
      <div key={pathname} className="rise">
        <Outlet />
      </div>
      <ThemeModal />
      {/* deploy tracker, toasts and the Liftoff redirect, on every page */}
      <DeployCenter />
      {/* Astro, the chat assistant (bring your own Anthropic key) */}
      <Assistant />
    </ToastProvider>
  );
}

const router = createBrowserRouter([
  {
    path: "/",
    element: <Layout />,
    children: [
      { index: true, element: <Navigate to="/overview" replace /> },
      { path: "overview", element: <Overview /> },
      { path: "projects", element: <Projects /> },
      { path: "build", element: <Build /> },
      { path: "deployments", element: <Deployments /> },
      { path: "infrastructure", element: <Infrastructure /> },
      { path: "observability", element: <Observability /> },
      { path: "settings", element: <Settings /> },
      { path: "setting", element: <Navigate to="/settings" replace /> },
      { path: "*", element: <Navigate to="/overview" replace /> },
    ],
  },
]);

export function App() {
  return (
    <ThemeProvider>
      <AuthGate>
        <RouterProvider router={router} />
      </AuthGate>
    </ThemeProvider>
  );
}
