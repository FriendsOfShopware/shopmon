import { ViteSSG } from "vite-ssg";

import "./app.css";

import App from "./App.vue";
import { routes, setupRouterGuards } from "./router";
import { i18n, initialLocale, loadLocale } from "./i18n";

export const createApp = ViteSSG(
  App,
  {
    routes,
    linkActiveClass: "active",
  },
  async ({ app, router, isClient }) => {
    app.use(i18n as any);
    // Awaited before mount, so a German page never flashes English first.
    if (isClient) await loadLocale(initialLocale);

    if (isClient) {
      setupRouterGuards(router);
    }
  },
);
