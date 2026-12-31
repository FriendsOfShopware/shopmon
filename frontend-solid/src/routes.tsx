// Route tree for the prototype slice. Routes outside the slice render a
// placeholder so navigation in the shell still works.
import { defineRoutes } from "@solidjs/router";
import { lazy } from "solid-js";

import AppLayout from "~/layouts/AppLayout";
import LoginLayout from "~/layouts/LoginLayout";
import NotPorted from "~/views/NotPorted";

export const routes = defineRoutes([
  { path: "/", component: () => <meta http-equiv="refresh" content="0;url=/account/login" /> },
  {
    path: "/account",
    component: LoginLayout,
    children: [
      { path: "/login", component: lazy(() => import("~/views/Login")), info: { titleKey: "nav.login" } },
      { path: "/*rest", component: NotPorted },
    ],
  },
  {
    path: "/app",
    component: AppLayout,
    children: [
      { path: "/shops", component: lazy(() => import("~/views/ListShops")), info: { titleKey: "nav.myShops" } },
      { path: "/*rest", component: NotPorted },
    ],
  },
  { path: "*404", component: NotPorted },
]);
