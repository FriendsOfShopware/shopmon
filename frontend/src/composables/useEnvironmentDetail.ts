import { requireMutation } from "@/helpers/apiError";
import { ref, computed, watch } from "vue";
import { useHead } from "@unhead/vue";
import { useI18n } from "vue-i18n";
import { useRoute } from "vue-router";
import { compareVersions } from "compare-versions";
import { apiLanguage } from "@/helpers/api";
import {
  clearEnvironmentCache,
  getEnvironment,
  getShopwareVersions,
  refreshEnvironment,
  subscribeToEnvironment,
  unsubscribeFromEnvironment,
  type EnvironmentDetail,
} from "@/api/generated";
import { useAlert } from "@/composables/useAlert";
import { readCache, writeCache } from "@/helpers/swrCache";

// Shared state across all callers. The composable is used by both the
// environment detail layout and the route child views; without a single shared
// instance each caller would fetch the same endpoints independently, firing
// every request (e.g. /info/shopware-versions) once per consumer.
const environment = ref<EnvironmentDetail | null>(null);
const isLoading = ref(false);
const isRefreshing = ref(false);
const isCacheClearing = ref(false);
const isSubscribed = ref(false);
const isSubscribing = ref(false);
const showEnvironmentRefreshModal = ref(false);
const shopwareVersions = ref<string[] | null>(null);
const latestShopwareVersion = ref<string | null>(null);

// shopwareVersions and latestShopwareVersion are still needed for the update wizard in DetailEnvironment.vue

// The environment id the shared state currently reflects, plus an in-flight
// promise so concurrent callers reuse the same load instead of duplicating it.
let loadedEnvironmentId: number | null = null;
let loadPromise: Promise<void> | null = null;
// A forced reload does not cancel the load before it, so the older response
// can land last; only the newest one may write the shared state.
let fetchSequence = 0;

export function useEnvironmentDetail() {
  const route = useRoute();
  const { t } = useI18n();
  const { success, error } = useAlert();

  const environmentId = computed(() => Number.parseInt(route.params.environmentId as string, 10));
  const pageTitle = computed(() => {
    const titleKey = route.meta.titleKey;
    return typeof titleKey === "string" ? t(titleKey) : "";
  });

  useHead({
    title: computed(() => {
      if (!environment.value?.name) {
        return pageTitle.value || undefined;
      }

      return pageTitle.value
        ? `${pageTitle.value} - ${environment.value.name}`
        : environment.value.name;
    }),
  });

  function applyShopwareVersions(names: string[]) {
    // The endpoint returns versions newest-first already.
    shopwareVersions.value = names.filter(
      // Exclude pre-releases (the changelog source uses lowercase "-rc").
      (version) =>
        !version.toLowerCase().includes("-rc") &&
        compareVersions(environment.value?.shopwareVersion ?? "", version) < 0,
    );
    latestShopwareVersion.value = shopwareVersions.value[0];
  }

  async function fetchEnvironment(id: number) {
    const sequence = ++fetchSequence;
    const cacheKey = `environment:${id}:${apiLanguage()}`;
    isLoading.value = true;

    // Show the last known state of this environment at once; the request
    // below replaces it. Skipped when the page already shows this environment.
    if (environment.value?.id !== id) {
      const cached = readCache<EnvironmentDetail>(cacheKey);
      environment.value = cached ?? null;
      isSubscribed.value = cached?.subscribed ?? false;
    }

    // Both requests start together: the versions list doesn't depend on the
    // environment, so waiting for it first cost a full round trip.
    const versionsRequest = getShopwareVersions();
    try {
      const { data } = await getEnvironment({
        path: { environmentId: id },
        query: { language: apiLanguage() },
      });
      if (sequence !== fetchSequence) return;
      environment.value = data ?? null;
      // Subscription status ships with the environment payload, no extra request.
      isSubscribed.value = data?.subscribed ?? false;
      // The environment token is a credential: keep it out of localStorage.
      if (data) writeCache(cacheKey, { ...data, environmentToken: undefined });

      const { data: shopwareVersionsData } = await versionsRequest;
      if (shopwareVersionsData && sequence === fetchSequence) {
        applyShopwareVersions(shopwareVersionsData.map((entry) => entry.name));
      }
    } catch (e) {
      error(e instanceof Error ? e.message : String(e));
    } finally {
      if (sequence === fetchSequence) isLoading.value = false;
    }
  }

  // Load the current environment, deduplicating concurrent callers. Passing
  // force re-fetches the same id (used after refresh/cache-clear actions).
  function loadEnvironment(force = false) {
    const id = environmentId.value;
    if (Number.isNaN(id)) return Promise.resolve();

    if (!force && loadedEnvironmentId === id && loadPromise) {
      return loadPromise;
    }

    loadedEnvironmentId = id;
    loadPromise = fetchEnvironment(id).finally(() => {
      loadPromise = null;
    });
    return loadPromise;
  }

  async function onRefresh(sitespeed: boolean) {
    if (environment.value?.organizationId && environment.value?.id) {
      try {
        isRefreshing.value = true;
        requireMutation(
          await refreshEnvironment({
            path: { environmentId: environment.value.id },
            body: { sitespeed },
          }),
          "Failed to update environment. Check the shop connection and try again.",
        );
        isRefreshing.value = false;
        showEnvironmentRefreshModal.value = false;
        await loadEnvironment(true);
        success(t("environment.refreshQueued"));
      } catch (e) {
        isRefreshing.value = false;
        error(e instanceof Error ? e.message : String(e));
      }
    }
  }

  async function onCacheClear() {
    if (environment.value?.organizationId && environment.value?.id) {
      try {
        isCacheClearing.value = true;
        requireMutation(
          await clearEnvironmentCache({
            path: { environmentId: environment.value.id },
          }),
          "Failed to update environment. Check the shop connection and try again.",
        );
        isCacheClearing.value = false;
        await loadEnvironment(true);
        success(t("environment.cacheCleared"));
      } catch (e) {
        isCacheClearing.value = false;
        error(e instanceof Error ? e.message : String(e));
      }
    }
  }

  async function toggleNotificationSubscription() {
    if (!environment.value) return;

    try {
      isSubscribing.value = true;

      if (isSubscribed.value) {
        requireMutation(
          await unsubscribeFromEnvironment({
            path: { environmentId: environment.value.id },
          }),
          "Failed to update environment. Check the shop connection and try again.",
        );
        isSubscribed.value = false;
        success(t("environment.unsubscribed"));
      } else {
        requireMutation(
          await subscribeToEnvironment({
            path: { environmentId: environment.value.id },
          }),
          "Failed to update environment. Check the shop connection and try again.",
        );
        isSubscribed.value = true;
        success(t("environment.subscribed"));
      }
    } catch (e) {
      error(e instanceof Error ? e.message : String(e));
    } finally {
      isSubscribing.value = false;
    }
  }

  // Load on mount and reload whenever the environment ID changes. A single
  // immediate watch covers both cases; loadEnvironment() dedupes so multiple
  // consumers mounting together still trigger only one fetch per id.
  watch(
    () => route.params.environmentId,
    () => {
      void loadEnvironment();
    },
    { immediate: true },
  );

  return {
    environment,
    isLoading,
    isRefreshing,
    isCacheClearing,
    isSubscribed,
    isSubscribing,
    showEnvironmentRefreshModal,
    shopwareVersions,
    latestShopwareVersion,
    loadEnvironment,
    onRefresh,
    onCacheClear,
    toggleNotificationSubscription,
  };
}
