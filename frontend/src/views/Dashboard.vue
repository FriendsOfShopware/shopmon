<template>
  <div v-if="shops && current">
    <!-- Page header -->
    <div class="mb-4 flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold tracking-tight sm:text-3xl">{{ $t("dashboard.title") }}</h1>
        <p class="mt-1 text-muted-foreground">{{ $t("dashboard.myEnvironments") }}</p>
      </div>
      <Button
        v-if="canManage && shops.length > 0 && !draft"
        variant="outline"
        @click="startEditing(current)"
      >
        <icon-fa6-solid:sliders class="mr-1.5 size-3.5" />
        {{ $t("dashboard.customize") }}
      </Button>
    </div>

    <!-- Saved dashboards -->
    <nav
      v-if="shops.length > 0 && !draft && (dashboards.length > 1 || canManage)"
      class="mb-4 flex gap-1 overflow-x-auto border-b text-sm"
      :aria-label="$t('dashboard.dashboards')"
    >
      <RouterLink
        v-for="item in dashboards"
        :key="item.id"
        :to="dashboardLink(item.id)"
        class="-mb-px max-w-60 shrink-0 truncate border-b-2 px-3 py-2 transition-colors"
        :class="
          item.id === current.id
            ? 'border-primary font-medium'
            : 'border-transparent text-muted-foreground hover:text-foreground'
        "
        :aria-current="item.id === current.id ? 'page' : undefined"
        >{{ item.name || $t("dashboard.allShops") }}</RouterLink
      >
      <button
        v-if="canManage"
        type="button"
        class="shrink-0 px-3 py-2 text-primary hover:underline"
        @click="startEditing(null)"
      >
        + {{ $t("dashboard.newDashboard") }}
      </button>
    </nav>

    <!-- Empty state -->
    <EmptyState
      v-if="shops.length === 0"
      :icon="IconFolder"
      :title="$t('shop.noShops')"
      :description="$t('shop.getStarted')"
    >
      <Button as-child>
        <RouterLink :to="{ name: 'account.shops.new' }">
          <icon-fa6-solid:plus class="mr-1.5 size-3" />
          {{ $t("shop.addShop") }}
        </RouterLink>
      </Button>
    </EmptyState>

    <div v-else class="grid items-start gap-4" :class="{ 'xl:grid-cols-[1fr_22rem]': draft }">
      <DashboardEditor
        v-if="draft"
        v-model:draft="draft"
        class="xl:sticky xl:top-20 xl:order-last xl:max-h-[calc(100vh-12rem)] xl:overflow-y-auto"
        :shops="sortedShops"
        :shops-changed="shopsChanged"
        :saving="saving"
        :error="saveError"
        @save="save"
        @cancel="draft = null"
        @remove="confirmingRemoval = true"
      />

      <EmptyState
        v-if="dashboardShops.length === 0"
        :icon="IconFolder"
        :title="$t('dashboard.noShopsLeft')"
        :description="$t('dashboard.noShopsLeftDescription')"
      />
      <div v-else class="grid min-w-0 items-start gap-4 lg:grid-cols-6">
        <Alert v-if="dashboardFailed && !dashboard" variant="destructive" class="lg:col-span-6">
          <AlertDescription class="flex items-center justify-between gap-4">
            {{ $t("dashboard.loadFailed") }}
            <Button variant="outline" size="sm" @click="loadDashboard">{{
              $t("dashboard.retry")
            }}</Button>
          </AlertDescription>
        </Alert>

        <div
          v-for="widget in visibleWidgets"
          :key="widget.type"
          class="min-w-0"
          :class="WIDTH_CLASSES[widget.width]"
        >
          <DashboardStatusCounts
            v-if="widget.type === 'status'"
            :shops="dashboardShops.length"
            :green="statusCounts.green"
            :yellow="statusCounts.yellow"
            :red="statusCounts.red"
            :filter="statusFilter"
            :filterable="hasShopList"
            @select="filterShops"
          />
          <DashboardChanges v-else-if="widget.type === 'recentChanges'" :changelogs="changelogs" />
          <section v-else-if="widget.type === 'shops'" ref="shopsSection" class="scroll-mt-16">
            <DashboardShops
              :shops="filteredShops"
              :default-env="defaultEnv"
              :env-count="envCount"
            />
          </section>
          <DashboardTasks
            v-else-if="dashboard"
            :tasks="dashboard.tasks"
            :environments-by-id="environmentsById"
          />
          <Skeleton v-else class="h-56 rounded-xl" />
        </div>
      </div>
    </div>

    <Dialog v-model:open="confirmingRemoval">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{
            draft?.id === DEFAULT_DASHBOARD_ID
              ? $t("dashboard.resetLayout")
              : $t("dashboard.deleteDashboard")
          }}</DialogTitle>
          <DialogDescription>{{
            draft?.id === DEFAULT_DASHBOARD_ID
              ? $t("dashboard.resetConfirm")
              : $t("dashboard.deleteConfirm", { name: current.name })
          }}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" @click="confirmingRemoval = false">{{
            $t("common.cancel")
          }}</Button>
          <Button
            :variant="draft?.id === DEFAULT_DASHBOARD_ID ? 'default' : 'destructive'"
            :disabled="saving"
            @click="remove"
            >{{
              draft?.id === DEFAULT_DASHBOARD_ID
                ? $t("dashboard.resetLayout")
                : $t("dashboard.deleteDashboard")
            }}</Button
          >
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>

  <!-- Loading skeleton -->
  <div v-else class="space-y-8">
    <div>
      <Skeleton class="mb-2 h-9 w-48" />
      <Skeleton class="h-5 w-64" />
    </div>
    <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
      <Skeleton v-for="i in 4" :key="i" class="h-24 rounded-xl" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import { useI18n } from "vue-i18n";
import {
  createDashboard,
  deleteDashboard,
  getAccountChangelogs,
  getAccountDashboard,
  listDashboards,
  updateDashboard,
  type AccountChangelog,
  type AccountDashboard,
  type AccountShop,
  type Dashboard,
  type DashboardList,
} from "@/api/generated";
import {
  useAccountEnvironments,
  fetchAccountEnvironments,
} from "@/composables/useAccountEnvironments";
import { useSession } from "@/composables/useSession";
import { useAccountShops } from "@/composables/useAccountShops";
import { useEnvironmentLookup } from "@/composables/useEnvironmentLookup";
import { requireMutation } from "@/helpers/apiError";
import {
  DEFAULT_DASHBOARD_ID,
  WIDTH_CLASSES,
  defaultDashboard,
  type StatusFilter,
} from "@/helpers/dashboard";
import { cachedLoad, orgCacheKey, removeCache, writeCache } from "@/helpers/swrCache";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Skeleton } from "@/components/ui/skeleton";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import EmptyState from "@/components/EmptyState.vue";
import DashboardChanges from "@/components/dashboard/DashboardChanges.vue";
import DashboardEditor from "@/components/dashboard/DashboardEditor.vue";
import DashboardShops from "@/components/dashboard/DashboardShops.vue";
import DashboardStatusCounts from "@/components/dashboard/DashboardStatusCounts.vue";
import DashboardTasks from "@/components/dashboard/DashboardTasks.vue";
import IconFolder from "~icons/fa6-solid/folder";

const route = useRoute();
const router = useRouter();
const { t } = useI18n();
const { activeOrganizationId } = useSession();

// The dashboard named in the address, so each one can be bookmarked.
const requestedId = computed(() => {
  const id = route.query.dashboard;
  return typeof id === "string" && id ? id : DEFAULT_DASHBOARD_ID;
});

function dashboardLink(id: string) {
  return {
    name: "account.dashboard",
    query: id === DEFAULT_DASHBOARD_ID ? {} : { dashboard: id },
  };
}

const dashboardList = ref<DashboardList | null>(null);
const dashboards = computed(() => dashboardList.value?.dashboards ?? []);
const canManage = computed(() => dashboardList.value?.canManage ?? false);
const current = computed(() =>
  dashboardList.value
    ? (dashboards.value.find((item) => item.id === requestedId.value) ?? dashboards.value[0])
    : null,
);

// What the page really shows: an address can name a dashboard that is gone or
// could not be loaded. Until the list is there, trust the address.
const shownId = computed(() => current.value?.id ?? requestedId.value);

const changelogs = ref<AccountChangelog[]>([]);
const dashboard = ref<AccountDashboard | null>(null);
const dashboardFailed = ref(false);
// Shared with the sidebar, so the dashboard and the sidebar make one request.
// `null` until there is something to show (cache or server), for the skeleton.
const { shops: sharedShops, loaded: shopsLoaded, fetchAccountShops } = useAccountShops();
const shops = computed<AccountShop[] | null>(() => (shopsLoaded.value ? sharedShops.value : null));

// Bumped on every load so a slow response from a previous organization or
// dashboard cannot overwrite the widgets after the user switched.
let loadGeneration = 0;
let listGeneration = 0;

async function loadDashboards() {
  const generation = ++listGeneration;
  const organizationId = activeOrganizationId.value;
  const fallback = { canManage: false, dashboards: [defaultDashboard()] };
  if (!organizationId) {
    dashboardList.value = fallback;
    return;
  }
  const data = await cachedLoad(
    orgCacheKey("dashboards"),
    () => listDashboards({ path: { orgId: organizationId } }),
    (list) => {
      if (generation === listGeneration) dashboardList.value = list;
    },
  );
  if (generation !== listGeneration) {
    // This answer may predate a change made meanwhile; keep the newer list cached.
    if (activeOrganizationId.value === organizationId && dashboardList.value) {
      writeCache(orgCacheKey("dashboards"), dashboardList.value);
    }
    return;
  }
  // Without the list, the standard layout still shows everything.
  if (!data) dashboardList.value ??= fallback;
  // A bookmarked dashboard that is gone, or one of another organization.
  else if (!data.dashboards.some((item) => item.id === requestedId.value)) {
    void router.replace(dashboardLink(DEFAULT_DASHBOARD_ID));
  }
}

function dashboardQuery() {
  return shownId.value === DEFAULT_DASHBOARD_ID ? undefined : { dashboardId: shownId.value };
}

function loadWidgets() {
  const generation = ++loadGeneration;
  dashboard.value = null;
  changelogs.value = [];
  // Cached answers show at once; the server's answers replace them.
  void cachedLoad(
    orgCacheKey(`dashboard-changelogs:${shownId.value}`),
    () => getAccountChangelogs({ query: dashboardQuery() }),
    (data) => {
      if (generation === loadGeneration) changelogs.value = data;
    },
  );
  void loadDashboard();
}

async function loadDashboard() {
  const generation = loadGeneration;
  dashboardFailed.value = false;
  const data = await cachedLoad(
    orgCacheKey(`dashboard:${shownId.value}`),
    () => getAccountDashboard({ query: dashboardQuery() }),
    (data) => {
      if (generation === loadGeneration) dashboard.value = data;
    },
  );
  if (generation === loadGeneration) dashboardFailed.value = data === undefined;
}

void loadDashboards();
loadWidgets();
void fetchAccountShops();

const { environments } = useAccountEnvironments();
const { byId: environmentsById, defaultEnv, envCount } = useEnvironmentLookup(environments);

// The shops of the current dashboard
const shopIds = computed(() =>
  !current.value || current.value.allShops ? null : new Set(current.value.shopIds),
);
const dashboardShops = computed(() =>
  (shops.value ?? []).filter((shop) => !shopIds.value || shopIds.value.has(shop.id)),
);
const sortedShops = computed(() =>
  [...(shops.value ?? [])].sort((a, b) => a.name.localeCompare(b.name)),
);

// Status counts based on default environments; they double as filters for the
// shops grid
const statusCounts = computed(() => {
  const counts = { green: 0, yellow: 0, red: 0 };
  for (const shop of dashboardShops.value) {
    const status = defaultEnv(shop)?.status;
    if (status === "green" || status === "yellow" || status === "red") counts[status]++;
  }
  return counts;
});
const statusFilter = ref<StatusFilter | null>(null);
const shopsSection = ref<HTMLElement[]>([]);
const filteredShops = computed(() => {
  if (!statusFilter.value || !hasShopList.value) return dashboardShops.value;
  return dashboardShops.value.filter((s) => defaultEnv(s)?.status === statusFilter.value);
});

// The grid can sit far below the counts, so bring it into view with the filter.
async function filterShops(status: StatusFilter | null) {
  statusFilter.value = statusFilter.value === status ? null : status;
  await nextTick();
  shopsSection.value[0]?.scrollIntoView?.({ behavior: "smooth", block: "start" });
}

// Editing works on a copy that is previewed right away and only then saved. A
// new dashboard has no id yet.
const draft = ref<Dashboard | null>(null);
const saving = ref(false);
const saveError = ref("");
const confirmingRemoval = ref(false);

const widgets = computed(() => draft.value?.widgets ?? current.value?.widgets ?? []);
const hasShopList = computed(() => widgets.value.some((widget) => widget.type === "shops"));
const visibleWidgets = computed(() =>
  dashboardFailed.value && !dashboard.value
    ? widgets.value.filter((widget) => widget.type !== "tasks")
    : widgets.value,
);
const shopsChanged = computed(() => {
  if (!draft.value || !current.value) return false;
  const chosen = (item: Dashboard) =>
    item.allShops ? "all" : [...item.shopIds].sort((a, b) => a - b).join();
  return chosen(draft.value) !== chosen(current.value);
});

function startEditing(source: Dashboard | null) {
  saveError.value = "";
  draft.value = source
    ? (JSON.parse(JSON.stringify(source)) as Dashboard)
    : { ...defaultDashboard(), id: "" };
}

async function save() {
  if (!draft.value) return;
  const { id, ...fields } = draft.value;
  const body = { ...fields, name: fields.name.trim() };
  await change(async (orgId) => {
    if (id) {
      requireMutation(
        await updateDashboard({ path: { orgId, dashboardId: id }, body }),
        t("dashboard.saveFailed"),
      );
      const saved = { id, ...body };
      return { id, apply: (list) => list.map((item) => (item.id === id ? saved : item)) };
    }
    const result = await createDashboard({ path: { orgId }, body });
    requireMutation(result, t("dashboard.saveFailed"));
    const created = { id: result.data!.id, ...body };
    return { id: created.id, apply: (list) => [...list, created] };
  });
}

async function remove() {
  const id = draft.value?.id;
  if (!id) return;
  await change(async (orgId) => {
    requireMutation(
      await deleteDashboard({ path: { orgId, dashboardId: id } }),
      t("dashboard.saveFailed"),
    );
    return {
      id: DEFAULT_DASHBOARD_ID,
      apply: (list) =>
        id === DEFAULT_DASHBOARD_ID
          ? list.map((item) => (item.id === id ? defaultDashboard() : item))
          : list.filter((item) => item.id !== id),
    };
  });
}

interface DashboardChange {
  /** Dashboard to show afterwards. */
  id: string;
  /** Repeats the change on the local list, so no second request can fail. */
  apply: (dashboards: Dashboard[]) => Dashboard[];
}

async function change(run: (organizationId: string) => Promise<DashboardChange>) {
  const organizationId = activeOrganizationId.value;
  if (!organizationId || saving.value) return;
  const edited = draft.value;
  const visit = [route.name, requestedId.value].join();
  saving.value = true;
  saveError.value = "";
  try {
    const { id, apply } = await run(organizationId);
    if (activeOrganizationId.value !== organizationId || !dashboardList.value) return;
    const shownBefore = shownId.value;
    listGeneration++;
    dashboardList.value = { ...dashboardList.value, dashboards: apply(dashboards.value) };
    writeCache(orgCacheKey("dashboards"), dashboardList.value);
    // Cached widgets may be about shops that were just taken out.
    removeCache(orgCacheKey(`dashboard:${id}`));
    removeCache(orgCacheKey(`dashboard-changelogs:${id}`));
    // Don't pull people back who went elsewhere in the meantime.
    if ([route.name, requestedId.value].join() !== visit) return;
    draft.value = null;
    window.scrollTo({ top: 0 });
    // The shops may have changed under the same id.
    if (id === shownBefore) loadWidgets();
    if (id !== requestedId.value) await router.push(dashboardLink(id));
  } catch (error) {
    if (draft.value === edited) {
      saveError.value = error instanceof Error ? error.message : t("dashboard.saveFailed");
    }
  } finally {
    saving.value = false;
    confirmingRemoval.value = false;
  }
}

watch(shownId, () => {
  // Leaving the page also clears the address.
  if (route.name !== "account.dashboard") return;
  draft.value = null;
  statusFilter.value = null;
  loadWidgets();
});

watch(activeOrganizationId, () => {
  // Drop everything of the previous org, so e.g. its status filter ("Warnings")
  // cannot hide every shop in the newly loaded organization.
  statusFilter.value = null;
  draft.value = null;
  dashboardList.value = null;
  fetchAccountEnvironments();
  void loadDashboards();
  loadWidgets();
  void fetchAccountShops({ force: true });
});
</script>
