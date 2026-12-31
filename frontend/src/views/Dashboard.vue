<template>
  <div v-if="shops">
    <!-- Page header -->
    <div class="mb-6">
      <h1 class="text-2xl font-bold tracking-tight sm:text-3xl">{{ $t("dashboard.title") }}</h1>
      <p class="mt-1 text-muted-foreground">{{ $t("dashboard.myEnvironments") }}</p>
    </div>

    <!-- Status counts, which double as filters for the shops grid -->
    <div
      v-if="shops.length > 0"
      class="mb-4 grid grid-cols-2 divide-x overflow-hidden rounded-xl border bg-card shadow-sm sm:grid-cols-4"
    >
      <button
        type="button"
        class="px-4 py-3 text-left transition-colors hover:bg-accent disabled:pointer-events-none sm:px-5"
        :class="{ 'bg-accent': statusFilter === null }"
        :aria-pressed="statusFilter === null"
        @click="filterShops(null)"
      >
        <div class="text-2xl font-bold tabular-nums">
          {{ shops.length }}
        </div>
        <div class="text-xs text-muted-foreground">{{ $t("dashboard.shops") }}</div>
      </button>
      <button
        type="button"
        class="px-4 py-3 text-left transition-colors hover:bg-accent disabled:pointer-events-none sm:px-5"
        :class="{ 'bg-accent': statusFilter === 'green' }"
        :aria-pressed="statusFilter === 'green'"
        :disabled="greenCount === 0"
        @click="filterShops('green')"
      >
        <div class="text-2xl font-bold tabular-nums text-success">
          {{ greenCount }}
        </div>
        <div class="text-xs text-muted-foreground">{{ $t("dashboard.healthy") }}</div>
      </button>
      <button
        type="button"
        class="px-4 py-3 text-left transition-colors hover:bg-accent disabled:pointer-events-none sm:px-5"
        :class="{ 'bg-accent': statusFilter === 'yellow' }"
        :aria-pressed="statusFilter === 'yellow'"
        :disabled="warnCount === 0"
        @click="filterShops('yellow')"
      >
        <div
          class="text-2xl font-bold tabular-nums"
          :class="warnCount > 0 ? 'text-warning' : 'text-muted-foreground'"
        >
          {{ warnCount }}
        </div>
        <div class="text-xs text-muted-foreground">{{ $t("dashboard.warnings") }}</div>
      </button>
      <button
        type="button"
        class="px-4 py-3 text-left transition-colors hover:bg-accent disabled:pointer-events-none sm:px-5"
        :class="{ 'bg-accent': statusFilter === 'red' }"
        :aria-pressed="statusFilter === 'red'"
        :disabled="errorCount === 0"
        @click="filterShops('red')"
      >
        <div
          class="text-2xl font-bold tabular-nums"
          :class="errorCount > 0 ? 'text-destructive' : 'text-muted-foreground'"
        >
          {{ errorCount }}
        </div>
        <div class="text-xs text-muted-foreground">{{ $t("dashboard.errors") }}</div>
      </button>
    </div>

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

    <template v-else>
      <!-- Extension updates -->
      <RouterLink
        v-if="dashboard && dashboard.extensionUpdates > 0"
        :to="{ name: 'account.extension.list' }"
        class="mb-4 flex items-center gap-3 rounded-xl border border-warning/20 bg-warning/5 px-4 py-3 text-sm transition-colors hover:bg-warning/10"
      >
        <icon-fa6-solid:arrow-up class="size-3.5 shrink-0 text-warning" />
        <span class="min-w-0 flex-1 font-medium">{{
          $t("dashboard.extensionUpdatesAvailable", { count: dashboard.extensionUpdates })
        }}</span>
        <icon-fa6-solid:chevron-right class="size-3 shrink-0 text-muted-foreground" />
      </RouterLink>

      <!-- Open problems across all shops -->
      <Alert v-if="dashboardFailed && !dashboard" variant="destructive" class="mb-4">
        <AlertDescription class="flex items-center justify-between gap-4">
          {{ $t("dashboard.loadFailed") }}
          <Button variant="outline" size="sm" @click="loadDashboard">{{
            $t("dashboard.retry")
          }}</Button>
        </AlertDescription>
      </Alert>
      <div v-else class="mb-4 grid items-start gap-4 lg:grid-cols-2">
        <template v-if="dashboard">
          <DashboardAttention
            :items="dashboard.attention"
            :total="dashboard.attentionTotal"
            :environments-by-id="environmentsById"
          />
          <DashboardAdvisories :items="dashboard.advisories" :total="dashboard.advisoriesTotal" />
        </template>
        <template v-else>
          <Skeleton class="h-56 rounded-xl" />
          <Skeleton class="h-56 rounded-xl" />
        </template>
      </div>

      <!-- Status history + Shopware versions -->
      <div class="mb-4 grid items-start gap-4 lg:grid-cols-3">
        <DashboardStatusHistory
          v-if="dashboard"
          :days="dashboard.statusHistory"
          class="lg:col-span-2"
        />
        <Skeleton v-else-if="!dashboardFailed" class="h-56 rounded-xl lg:col-span-2" />

        <!-- Version distribution -->
        <CardSection :icon="IconCodeBranch" :title="$t('dashboard.shopwareVersions')">
          <div class="space-y-2">
            <div
              v-for="version in versionDistribution"
              :key="version.version"
              class="flex min-w-0 items-center gap-3"
            >
              <Badge variant="secondary" class="min-w-20 shrink-0 justify-center font-mono text-xs">
                {{ version.version }}
              </Badge>
              <div class="min-w-0 flex-1">
                <div class="h-2 overflow-hidden rounded-full bg-muted">
                  <div
                    class="h-full rounded-full bg-primary transition-all"
                    :style="{ width: `${(version.count / environments.length) * 100}%` }"
                  />
                </div>
              </div>
              <span class="w-6 text-right text-xs tabular-nums text-muted-foreground">{{
                version.count
              }}</span>
            </div>
          </div>
        </CardSection>
      </div>

      <!-- Recent changes -->
      <CardSection :icon="IconClockRotateLeft" :title="$t('dashboard.lastChanges')" class="mb-8">
        <div
          v-if="changelogs.length === 0"
          class="flex flex-col items-center gap-2 py-8 text-center text-muted-foreground"
        >
          <icon-fa6-solid:clock-rotate-left class="size-8 opacity-30" />
          <p class="text-sm">{{ $t("dashboard.noRecentChanges") }}</p>
        </div>
        <div v-else class="space-y-1.5">
          <RouterLink
            v-for="log in changelogs.slice(0, 8)"
            :key="log.id"
            :to="{
              name: 'account.environments.detail',
              params: { environmentId: log.environmentId },
            }"
            class="flex min-w-0 flex-col gap-1 rounded-lg px-3 py-2 transition-colors hover:bg-accent sm:flex-row sm:items-center sm:gap-3"
          >
            <div class="flex min-w-0 items-center gap-3">
              <span class="shrink-0 text-xs tabular-nums text-muted-foreground">{{
                formatDate(log.date)
              }}</span>
              <Separator orientation="vertical" class="h-4" />
              <span class="min-w-0 truncate text-sm font-medium">{{ changelogTitle(log) }}</span>
            </div>
            <span class="min-w-0 truncate text-xs text-muted-foreground sm:flex-1">{{
              sumChanges(log)
            }}</span>
          </RouterLink>
        </div>
      </CardSection>

      <!-- Shops grid -->
      <section ref="shopsSection" class="scroll-mt-16">
        <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          <RouterLink
            v-for="shop in filteredShops"
            :key="shop.id"
            :to="shopLink(shop)"
            class="group relative flex items-start gap-3 rounded-xl border bg-card p-4 shadow-sm transition-all duration-200 hover:border-primary/30 hover:shadow-md"
          >
            <div
              class="flex size-10 shrink-0 items-center justify-center rounded-lg border bg-muted"
            >
              <img
                v-if="defaultEnv(shop)?.favicon"
                :src="defaultEnv(shop)!.favicon!"
                alt=""
                class="size-5 rounded"
              />
              <icon-fa6-solid:folder v-else class="size-4 text-muted-foreground/50" />
            </div>
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span
                  class="truncate font-semibold leading-tight transition-colors group-hover:text-primary"
                  >{{ shop.name }}</span
                >
                <StatusIcon v-if="defaultEnv(shop)" :status="defaultEnv(shop)!.status" />
              </div>
              <div class="mt-1.5 flex items-center gap-2">
                <Badge v-if="defaultEnv(shop)" variant="secondary" class="font-mono text-xs">
                  {{ defaultEnv(shop)!.shopwareVersion }}
                </Badge>
                <span v-if="envCount(shop) > 1" class="text-xs text-muted-foreground">
                  {{ $t("shop.envCount", { count: envCount(shop) }) }}
                </span>
              </div>
            </div>
          </RouterLink>
        </div>
      </section>
    </template>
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
import { RouterLink } from "vue-router";
import { sumChanges } from "@/helpers/changelogSummary";
import { formatDate } from "@/helpers/formatter";
import {
  getAccountChangelogs,
  getAccountDashboard,
  type AccountChangelog,
  type AccountDashboard,
  type AccountShop,
} from "@/api/generated";
import {
  useAccountEnvironments,
  fetchAccountEnvironments,
} from "@/composables/useAccountEnvironments";
import { useSession } from "@/composables/useSession";
import { useAccountShops } from "@/composables/useAccountShops";
import { useEnvironmentLookup } from "@/composables/useEnvironmentLookup";
import { cachedLoad, orgCacheKey } from "@/helpers/swrCache";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { Button } from "@/components/ui/button";
import StatusIcon from "@/components/StatusIcon.vue";
import EmptyState from "@/components/EmptyState.vue";
import CardSection from "@/components/CardSection.vue";
import DashboardAdvisories from "@/components/dashboard/DashboardAdvisories.vue";
import DashboardAttention from "@/components/dashboard/DashboardAttention.vue";
import DashboardStatusHistory from "@/components/dashboard/DashboardStatusHistory.vue";
import IconFolder from "~icons/fa6-solid/folder";
import IconCodeBranch from "~icons/fa6-solid/code-branch";
import IconClockRotateLeft from "~icons/fa6-solid/clock-rotate-left";

const { activeOrganizationId } = useSession();

const changelogs = ref<AccountChangelog[]>([]);
const dashboard = ref<AccountDashboard | null>(null);
const dashboardFailed = ref(false);
// Shared with the sidebar, so the dashboard and the sidebar make one request.
// `null` until there is something to show (cache or server), for the skeleton.
const { shops: sharedShops, loaded: shopsLoaded, fetchAccountShops } = useAccountShops();
const shops = computed<AccountShop[] | null>(() => (shopsLoaded.value ? sharedShops.value : null));

// Bumped on every load so a slow response from a previous organization
// cannot overwrite the widgets after the user switched.
let loadGeneration = 0;

function loadDashboardData(orgChanged = false) {
  const generation = ++loadGeneration;
  // Cached answers show at once; the server's answers replace them.
  void cachedLoad(
    orgCacheKey("dashboard-changelogs"),
    () => getAccountChangelogs(),
    (data) => {
      if (generation === loadGeneration) changelogs.value = data;
    },
  );
  void loadDashboard();
  void fetchAccountShops({ force: orgChanged });
}

async function loadDashboard() {
  const generation = loadGeneration;
  dashboardFailed.value = false;
  const data = await cachedLoad(
    orgCacheKey("dashboard"),
    () => getAccountDashboard(),
    (data) => {
      if (generation === loadGeneration) dashboard.value = data;
    },
  );
  if (generation === loadGeneration) dashboardFailed.value = data === undefined;
}

loadDashboardData();

const { environments } = useAccountEnvironments();
const { byId: environmentsById, defaultEnv, envCount } = useEnvironmentLookup(environments);

// Header stats double as filters for the shops grid
type StatusFilter = "green" | "yellow" | "red";
const statusFilter = ref<StatusFilter | null>(null);
const shopsSection = ref<HTMLElement | null>(null);

// The grid sits below the widgets, so bring it into view with the filter.
async function filterShops(status: StatusFilter | null) {
  statusFilter.value = statusFilter.value === status ? null : status;
  await nextTick();
  shopsSection.value?.scrollIntoView?.({ behavior: "smooth", block: "start" });
}

watch(activeOrganizationId, () => {
  // Drop status filter so a selection from the previous org (e.g. "Warnings")
  // cannot hide every shop in the newly loaded organization.
  statusFilter.value = null;
  dashboard.value = null;
  fetchAccountEnvironments();
  loadDashboardData(true);
});

function shopLink(shop: AccountShop) {
  // A shop without a default environment (e.g. its last environment was deleted)
  // has nowhere to point an environment link, so send the user to the shop itself.
  if (shop.defaultEnvironmentId == null) {
    return { name: "account.shops.edit", params: { shopId: shop.id } };
  }
  return {
    name: "account.environments.detail",
    params: { environmentId: shop.defaultEnvironmentId },
  };
}

// Status counts based on default environments
const greenCount = computed(
  () => (shops.value ?? []).filter((s) => defaultEnv(s)?.status === "green").length,
);
const warnCount = computed(
  () => (shops.value ?? []).filter((s) => defaultEnv(s)?.status === "yellow").length,
);
const errorCount = computed(
  () => (shops.value ?? []).filter((s) => defaultEnv(s)?.status === "red").length,
);

const filteredShops = computed(() => {
  if (!statusFilter.value) return shops.value ?? [];
  return (shops.value ?? []).filter((s) => defaultEnv(s)?.status === statusFilter.value);
});

function changelogTitle(log: AccountChangelog) {
  if (!log.environmentShopName) return log.environmentName;
  return `${log.environmentShopName} · ${log.environmentName}`;
}

// Shopware version distribution (still per-environment for accuracy)
const versionDistribution = computed(() => {
  const counts = new Map<string, number>();
  for (const env of environments.value) {
    if (!env.shopwareVersion) continue;
    counts.set(env.shopwareVersion, (counts.get(env.shopwareVersion) ?? 0) + 1);
  }
  return Array.from(counts.entries())
    .map(([version, count]) => ({ version, count }))
    .sort((a, b) => b.count - a.count);
});
</script>
