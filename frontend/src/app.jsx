// App.jsx
import { Header } from "./components/common/Header";
import { NavHeader } from "./components/common/NavHeader";
import {
  createBrowserRouter,
  RouterProvider,
  Outlet,
  Navigate
} from "react-router-dom";
import './index.css'
import { Overview } from "./pages/Overview";
import { Deployments } from "./pages/Deployments";
import { Infrastructure } from "./pages/Infrastructure";
import { Observability } from "./pages/Observability";
import { Projects } from "./pages/Projects";
import { Settings } from "./pages/Settings";


function Layout() {
  return (
    <>
      <Header />
      <NavHeader />
      <Outlet />
    </>
  );
}

const router = createBrowserRouter([
  {
    path: "/",
    element: <Layout />,
    children: [
      { index: true, element: <Navigate to="/overview"/> },
      {path: "overview", element: <Overview /> },
      {path:"projects",element:<Projects/>},
      {path:"deployments",element:<Deployments></Deployments>},
      {path:"infrastructure",element:<Infrastructure></Infrastructure>},
      {path:"observability",element:<Observability></Observability>},
       {path:"setting",element:<Settings></Settings>},
    ],
  },
]);

export function App() {
  return <RouterProvider router={router} />;
}
