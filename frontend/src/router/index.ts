import type { RouteLocationNormalized, Router } from "vue-router";

import { useReturnUrl } from "@/composables/useReturnUrl";
import { useSession, fetchSession, hasCachedSession } from "@/composables/useSession";
import { useInstanceConfig } from "@/composables/useInstanceConfig";
import { getToken, setToken } from "@/helpers/api";
import { fetchAccountEnvironments } from "@/composables/useAccountEnvironments";
import { fetchAccountShops } from "@/composables/useAccountShops";
import { exchangeCode } from "@/api/generated";
import { loadI18nSections, type I18nSection } from "@/i18n";

export { routes } from "./routes";

let initialLoad: Promise<void> | null = null;

const publicPages = [
  "home",
  "privacy",
  "imprint",
  "not-found",
  "account.login",
  "account.register",
  "account.confirm",
  "account.forgot.password",
  "account.forgot.password.confirm",
  "auth.callback",
  "auth.sso.callback",
  "account.advisories.list",
  "account.advisories.detail",
];

// Starts downloading the lazy route chunks of `to` so they load in parallel
// with the session check instead of after it (one round trip less).
export function preloadRouteComponents(to: Pick<RouteLocationNormalized, "matched">) {
  for (const record of to.matched) {
    for (const component of Object.values(record.components ?? {})) {
      if (typeof component === "function" && !("__vccOpts" in component)) {
        void (component as () => Promise<unknown>)().catch(() => {});
      }
    }
  }
}

function routeI18nSections(to: Pick<RouteLocationNormalized, "matched">): I18nSection[] {
  return [...new Set(to.matched.flatMap((record) => record.meta.i18nSections ?? []))];
}

// Registered on the server too, so prerendered pages include these messages.
export function setupI18nSectionGuard(router: Router) {
  router.beforeResolve(async (to) => {
    await loadI18nSections(routeI18nSections(to));
  });
}

export function setupRouterGuards(router: Router) {
  router.beforeEach(async (to: RouteLocationNormalized) => {
    preloadRouteComponents(to);
    // Starts loading the route's message sections alongside its chunks; the
    // beforeResolve guard below waits for them.
    void loadI18nSections(routeI18nSections(to)).catch(() => {});

    // Handle OAuth/SSO callback code — exchange for token
    if (to.query.code && !to.query.state) {
      const { data } = await exchangeCode({
        body: { code: to.query.code as string },
      });
      if (data?.token) {
        setToken(data.token);
        await fetchSession();
      }
      const { code: _removed, ...remainingQuery } = to.query;
      return { path: to.path, query: remainingQuery };
    }

    const { session, loading } = useSession();

    // On first navigation, load session and instance config in parallel.
    // A session and config from the cache let the page render at once; they
    // are revalidated in the background, and a revoked session then sends the
    // user to the login page.
    initialLoad ??= (() => {
      const { load: loadConfig } = useInstanceConfig();
      const promises: Promise<unknown>[] = [loadConfig()];
      if (hasCachedSession()) {
        void fetchSession().then((fresh) => {
          const current = router.currentRoute.value;
          if (!fresh && !publicPages.includes(current.name as string)) {
            useReturnUrl().setReturnUrl(current.fullPath);
            void router.replace({ name: "account.login" });
          }
        });
      } else if (loading.value) {
        promises.push(fetchSession());
      }
      // The sidebar and most pages need these lists; with a token, request
      // them alongside the session instead of after the layout mounts.
      if (getToken() && !publicPages.includes(to.name as string)) {
        void fetchAccountShops();
        void fetchAccountEnvironments();
      }
      return Promise.all(promises).then(
        () => undefined,
        (err) => {
          initialLoad = null; // retry on the next navigation
          throw err;
        },
      );
    })();
    await initialLoad;

    // redirect to the login page if not logged in and trying to access a restricted page
    const authRequired = !publicPages.includes(to.name as string);
    const { setReturnUrl } = useReturnUrl();

    if (authRequired && !session.value) {
      setReturnUrl(to.fullPath);
      // An invitation link may reach someone without an account yet: carry the
      // invitation so the login page can offer signup from it.
      if (to.name === "account.organization.accept") {
        return { name: "account.login", query: { invitation: String(to.params.token) } };
      }
      return { name: "account.login" };
    } else if (to.name === "account.login") {
      setReturnUrl("/app/dashboard");
    }

    // Block registration page when registration is disabled, unless the visitor
    // signs up from an organization invitation
    const { config } = useInstanceConfig();
    if (
      to.name === "account.register" &&
      config.value &&
      !config.value.registrationEnabled &&
      !to.query.invitation
    ) {
      return { name: "account.login" };
    }

    // Redirect to onboarding if user has no active organization
    if (
      session.value &&
      !session.value.session.activeOrganizationId &&
      authRequired &&
      to.name !== "account.onboarding" &&
      to.name !== "account.organization.accept" &&
      to.name !== "account.organization.reject"
    ) {
      return { name: "account.onboarding" };
    }

    // Check admin routes
    if (to.path.startsWith("/admin") && session.value) {
      const userRole = session.value.user.role;
      if (userRole !== "admin") {
        return { name: "home" };
      }
    }
  });
}
