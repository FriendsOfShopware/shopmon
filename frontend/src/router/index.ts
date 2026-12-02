import type { RouteLocationNormalized, Router } from "vue-router";

import { useReturnUrl } from "@/composables/useReturnUrl";
import { useSession, fetchSession } from "@/composables/useSession";
import { useInstanceConfig } from "@/composables/useInstanceConfig";
import { setToken } from "@/helpers/api";
import { exchangeCode } from "@/api/generated";

export { routes } from "./routes";

let initialSessionLoaded = false;

export function setupRouterGuards(router: Router) {
  router.beforeEach(async (to: RouteLocationNormalized) => {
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

    // On first navigation, load session and instance config in parallel
    if (!initialSessionLoaded) {
      const { load: loadConfig } = useInstanceConfig();
      const promises: Promise<unknown>[] = [loadConfig()];
      if (loading.value) {
        promises.push(fetchSession());
      }
      await Promise.all(promises);
      initialSessionLoaded = true;
    }

    // redirect to the login page if not logged in and trying to access a restricted page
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
