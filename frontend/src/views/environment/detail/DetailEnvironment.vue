<template>
  <div v-if="environment" class="grid grid-cols-1 items-start gap-4 lg:grid-cols-3">
    <div class="min-w-0 space-y-4 lg:col-span-2">
      <!-- Everything open, in one list -->
      <Card class="gap-0 overflow-hidden py-0">
        <div class="flex items-center justify-between gap-4 border-b px-4 py-3">
          <h2 class="font-semibold">{{ $t("shopDetail.needsAttention") }}</h2>
          <span v-if="attentionItems.length" class="text-sm text-muted-foreground">{{
            $t("shopDetail.openCount", { count: openCount })
          }}</span>
        </div>

        <RouterLink
          v-for="item in attentionItems"
          :key="item.key"
          :to="sectionRoute(item.section)"
          class="flex items-center gap-3 border-b px-4 py-3 text-sm transition-colors last:border-0 hover:bg-accent"
        >
          <icon-fa6-solid:circle-arrow-up
            v-if="item.level === 'info'"
            class="size-4 shrink-0 text-info"
          />
          <StatusIcon v-else :status="item.level" class="shrink-0" />
          <div class="min-w-0 flex-1">
            <div class="font-medium wrap-break-word">{{ item.title }}</div>
            <div v-if="item.description" class="truncate text-xs text-muted-foreground">
              {{ item.description }}
            </div>
          </div>
          <span class="shrink-0 text-xs text-muted-foreground max-sm:hidden">{{ item.area }}</span>
          <icon-fa6-solid:chevron-right class="size-2.5 shrink-0 text-muted-foreground" />
        </RouterLink>

        <RouterLink
          v-if="passedChecks > 0"
          :to="sectionRoute('checks')"
          class="flex items-center gap-2 bg-success/5 px-4 py-2.5 text-sm text-success hover:bg-success/10"
        >
          <icon-fa6-solid:circle-check class="size-3.5 shrink-0" />
          {{ $t("shopDetail.checksPassed", { count: passedChecks }, passedChecks) }}
        </RouterLink>
        <!-- No results is not the same as no problems. -->
        <div
          v-else-if="!environment.checks?.length"
          class="flex items-center gap-2 px-4 py-2.5 text-sm text-muted-foreground"
        >
          <icon-fa6-solid:circle-info class="size-3.5 shrink-0" />
          {{ $t("shopDetail.noCheckResults") }}
        </div>
      </Card>

      <!-- Recent changes -->
      <Card class="gap-0 overflow-hidden py-0">
        <div class="flex items-center justify-between gap-4 border-b px-4 py-3">
          <h2 class="font-semibold">{{ $t("shopDetail.recentChanges") }}</h2>
          <RouterLink
            :to="sectionRoute('changelog')"
            class="text-sm text-primary hover:underline"
            >{{ $t("shopDetail.viewAllChanges") }}</RouterLink
          >
        </div>
        <div v-if="recentChangelogs.length === 0" class="px-4 py-3 text-sm text-muted-foreground">
          {{ $t("shopDetail.noRecentChanges") }}
        </div>
        <button
          v-for="changelog in recentChangelogs"
          :key="changelog.id"
          type="button"
          class="flex w-full cursor-pointer items-center gap-4 border-b px-4 py-2.5 text-left text-sm transition-colors last:border-0 hover:bg-accent"
          @click="openEnvironmentChangelog(changelog)"
        >
          <span class="shrink-0 tabular-nums text-muted-foreground">{{
            formatDate(changelog.date)
          }}</span>
          <span class="min-w-0 flex-1 truncate">{{ sumChanges(changelog) }}</span>
          <icon-fa6-solid:chevron-right class="size-2.5 shrink-0 text-muted-foreground" />
        </button>
      </Card>
    </div>

    <!-- Shop facts -->
    <Card class="min-w-0 gap-0 overflow-hidden py-0">
      <div class="border-b px-4 py-3">
        <h2 class="font-semibold">{{ $t("shopDetail.details") }}</h2>
      </div>
      <dl class="space-y-2.5 px-4 py-3 text-sm">
        <div v-for="item in infoItems" :key="item.label" class="flex justify-between gap-4">
          <dt class="text-muted-foreground">{{ item.label }}</dt>
          <dd class="min-w-0 text-right font-medium wrap-break-word">{{ item.value }}</dd>
        </div>
      </dl>
      <div class="flex items-center justify-between gap-2 border-t px-4 py-2.5 text-sm">
        <span class="flex items-center gap-1 text-muted-foreground">
          {{ $t("environment.bypassAuthHeader") }}
          <Tooltip>
            <TooltipTrigger :aria-label="$t('shopDetail.learnMore')">
              <icon-fa6-solid:circle-info class="size-3 text-info" />
            </TooltipTrigger>
            <TooltipContent class="max-w-xs">
              {{ $t("environment.bypassAuthHeaderTooltip") }}
            </TooltipContent>
          </Tooltip>
        </span>
        <Button
          variant="outline"
          size="sm"
          class="h-7 shrink-0 text-xs"
          :aria-label="$t('common.copyToken')"
          :disabled="!environment.environmentToken"
          @click="copyToken"
        >
          <icon-fa6-solid:copy class="mr-1 size-3" />
          {{ $t("common.copy") }}
        </Button>
      </div>
      <div v-if="hasShopwareUpdate" class="space-y-2 border-t px-4 py-3 text-sm">
        <a
          :href="`https://github.com/shopware/platform/releases/tag/v${latestShopwareVersion}`"
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex items-center gap-1.5 text-primary hover:underline"
        >
          {{ $t("shopDetail.shopwareUpdate", { version: latestShopwareVersion }) }}
          <icon-fa6-solid:arrow-up-right-from-square class="size-2.5" />
        </a>
        <Button variant="outline" size="sm" class="w-full" @click="openUpdateWizard">
          {{ $t("shopDetail.compatibilityCheck") }}
        </Button>
      </div>
    </Card>

    <!-- Modals -->
    <EnvironmentChangelog
      :show="viewEnvironmentChangelogDialog"
      :changelog="dialogEnvironmentChangelog"
      @close="closeEnvironmentChangelog"
    />
    <ShopwareUpdateWizard
      :show="viewUpdateWizardDialog"
      :shopware-versions="shopwareVersions"
      :loading="loadingUpdateWizard"
      :extensions="dialogUpdateWizard"
      @close="viewUpdateWizardDialog = false"
      @version-selected="loadUpdateWizard"
    />
  </div>
</template>

<script setup lang="ts">
import {
  checkExtensionCompatibility,
  getEnvironmentChangelogs,
  type AccountChangelog,
  type EnvironmentExtension as Extension,
} from "@/api/generated";
import {
  accountFindingsLevel,
  outdatedExtensions,
  overdueTasks,
  ungroupedChecks,
  type AttentionLevel,
} from "@/helpers/environmentAttention";
import { translateCheckMessage } from "@/helpers/i18n";
import { formatDate, formatDateTime } from "@/helpers/formatter";
import { compareByCompatibilitySeverity } from "@/helpers/extensionCompatibility";
import { useEnvironmentDetail } from "@/composables/useEnvironmentDetail";
import { useEnvironmentChangelogModal } from "@/composables/useEnvironmentChangelogModal";
import EnvironmentChangelog from "@/components/modal/ShopChangelog.vue";
import { ref, computed, watch } from "vue";
import { RouterLink, useRoute } from "vue-router";
import { useAlert } from "@/composables/useAlert";
import { sumChanges } from "@/helpers/changelogSummary";
import { uptimeSummary } from "@/helpers/uptime";
import { useI18n } from "vue-i18n";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import StatusIcon from "@/components/StatusIcon.vue";

type ExtensionWithCompatibility = Extension & {
  compatibility?: { name: string; label: string; type: string };
};

const route = useRoute();
const { t } = useI18n();
const { error, success } = useAlert();
const { environment, shopwareVersions, latestShopwareVersion } = useEnvironmentDetail();

type Section = "checks" | "extensions" | "tasks" | "accounts" | "changelog";

function sectionRoute(section: Section) {
  return {
    name: `account.environments.detail.${section}`,
    params: { environmentId: route.params.environmentId },
  };
}

interface AttentionItem {
  key: string;
  level: AttentionLevel;
  title: string;
  description?: string;
  area: string;
  section: Section;
}

// A shop with many failing checks would push everything else off the page.
const MAX_CHECKS = 6;

const openEnvironmentChecks = computed(() =>
  environment.value ? ungroupedChecks(environment.value) : [],
);
const hiddenChecks = computed(() => Math.max(0, openEnvironmentChecks.value.length - MAX_CHECKS));

const attentionItems = computed<AttentionItem[]>(() => {
  const env = environment.value;
  if (!env) return [];

  const items: AttentionItem[] = openEnvironmentChecks.value.slice(0, MAX_CHECKS).map((check) => ({
    key: check.id,
    level: check.level === "red" ? "red" : "yellow",
    title: translateCheckMessage(check),
    area: t("nav.checks"),
    section: "checks",
  }));

  if (hiddenChecks.value > 0) {
    items.push({
      key: "more-checks",
      level: openEnvironmentChecks.value[MAX_CHECKS]?.level === "red" ? "red" : "yellow",
      title: t("shopDetail.moreChecks", { count: hiddenChecks.value }, hiddenChecks.value),
      area: t("nav.checks"),
      section: "checks",
    });
  }

  const accounts = { area: t("nav.accounts"), section: "accounts" as const };
  // Open findings are stored, so they still need review whatever the last
  // fetch did. A failed or missing read is reported alongside them.
  if (env.openAccountFindings > 0) {
    items.push({
      key: "account-findings",
      level: accountFindingsLevel(env),
      title: t(
        "accounts.pendingReview",
        { count: env.openAccountFindings },
        env.openAccountFindings,
      ),
      ...accounts,
    });
  }
  const accountState = env.accountMonitoringState || "pending";
  if (accountState !== "ok" && accountState !== "off") {
    items.push({
      key: "account-state",
      level: "yellow",
      title: t(`accounts.state.${accountState}`),
      ...accounts,
    });
  }

  const tasks = overdueTasks(env);
  if (tasks.length > 0) {
    items.push({
      key: "overdue-tasks",
      level: "yellow",
      title: t("shopDetail.tasksOverdue", { count: tasks.length }, tasks.length),
      description: tasks.map((task) => task.name).join(", "),
      area: t("nav.scheduledTasks"),
      section: "tasks",
    });
  }

  const extensions = outdatedExtensions(env);
  if (extensions.length > 0) {
    items.push({
      key: "outdated-extensions",
      level: "info",
      title: t("shopDetail.extensionUpdates", { count: extensions.length }, extensions.length),
      description: extensions
        .map((ext) => `${ext.label} ${ext.version} → ${ext.latestVersion}`)
        .join(", "),
      area: t("nav.extensions"),
      section: "extensions",
    });
  }

  const order: Record<AttentionLevel, number> = { red: 0, yellow: 1, info: 2 };
  return items.sort((a, b) => order[a.level] - order[b.level]);
});

// The "more checks" row stands for several entries.
const openCount = computed(
  () => attentionItems.value.length + (hiddenChecks.value > 0 ? hiddenChecks.value - 1 : 0),
);

const passedChecks = computed(
  () => environment.value?.checks?.filter((check) => check.level === "green").length ?? 0,
);

const hasShopwareUpdate = computed(
  () =>
    !!latestShopwareVersion.value &&
    latestShopwareVersion.value !== environment.value?.shopwareVersion,
);

const uptimeSummaryText = computed(() => uptimeSummary(environment.value?.uptime, t));

// Info grid items
const infoItems = computed(() => {
  if (!environment.value) return [];
  return [
    { label: t("shopDetail.shopwareVersion"), value: environment.value.shopwareVersion },
    { label: t("shopDetail.phpVersion"), value: environment.value.phpVersion ?? "-" },
    { label: t("shopDetail.databaseVersion"), value: environment.value.databaseVersion ?? "-" },
    {
      label: t("shopDetail.lastCheckedAt"),
      value: formatDateTime(environment.value.lastScrapedAt),
    },
    { label: t("shopDetail.uptime"), value: uptimeSummaryText.value },
    {
      label: t("shopDetail.lastShopUpdate"),
      value: environment.value.lastChangelog?.date
        ? formatDate(environment.value.lastChangelog.date)
        : t("common.never"),
    },
    {
      label: t("shopDetail.lastDeployment"),
      value: environment.value.lastDeploymentAt
        ? formatDateTime(environment.value.lastDeploymentAt)
        : t("common.never"),
    },
    { label: t("shopDetail.environment"), value: environment.value.cache?.environment ?? "-" },
    { label: t("shopDetail.cacheAdapter"), value: environment.value.cache?.cacheAdapter ?? "-" },
    {
      label: t("shopDetail.httpCache"),
      value: environment.value.cache?.httpCache ? t("common.enabled") : t("common.disabled"),
    },
    {
      label: t("environment.accountMonitoring"),
      value:
        environment.value.accountMonitoringState === "off"
          ? t("common.disabled")
          : t("common.enabled"),
    },
  ];
});

async function copyToken() {
  if (environment.value?.environmentToken) {
    await navigator.clipboard.writeText(environment.value.environmentToken);
    success(t("environment.tokenCopied"));
  }
}

// Changelogs
const {
  viewEnvironmentChangelogDialog,
  dialogEnvironmentChangelog,
  openEnvironmentChangelog,
  closeEnvironmentChangelog,
} = useEnvironmentChangelogModal();

// The changelog history is paginated on its own tab, so the overview fetches
// just the handful of entries it previews. Only the newest request may write to
// the preview, so a slow response cannot show a previous environment's history.
const recentChangelogs = ref<AccountChangelog[]>([]);
let changelogRequestId = 0;

watch(
  () => environment.value?.id,
  async (id) => {
    const request = ++changelogRequestId;
    recentChangelogs.value = [];
    if (!id) return;

    const { data, error: responseError } = await getEnvironmentChangelogs({
      path: { environmentId: id },
      query: { limit: 5, offset: 0 },
    });
    if (request !== changelogRequestId) return;

    // The client resolves with an error instead of throwing, so a failed
    // request must not be rendered as an empty history.
    if (responseError || !data) {
      error(t("shopDetail.failedLoadChangelogs"));
      return;
    }
    recentChangelogs.value = data.entries;
  },
  { immediate: true },
);

// Update wizard
const viewUpdateWizardDialog = ref(false);
const loadingUpdateWizard = ref(false);
const dialogUpdateWizard = ref<ExtensionWithCompatibility[] | null>(null);

function openUpdateWizard() {
  dialogUpdateWizard.value = null;
  viewUpdateWizardDialog.value = true;
}

async function loadUpdateWizard(version: string) {
  if (!environment.value?.extensions) return;
  loadingUpdateWizard.value = true;

  try {
    const { data: pluginCompatibility } = await checkExtensionCompatibility({
      body: {
        currentVersion: environment.value.shopwareVersion,
        futureVersion: version,
        extensions: environment.value.extensions.map((e) => ({ name: e.name, version: e.version })),
      },
    });

    if (!pluginCompatibility) return;

    const extensions = JSON.parse(
      JSON.stringify(environment.value.extensions),
    ) as ExtensionWithCompatibility[];
    for (const ext of extensions) {
      const compat = pluginCompatibility.find((p) => p.name === ext.name);
      ext.compatibility = compat
        ? (compat.status as ExtensionWithCompatibility["compatibility"])
        : undefined;
    }

    dialogUpdateWizard.value = extensions.sort((a, b) => {
      if (a.active !== b.active) return a.active ? -1 : 1;
      const severityDiff = compareByCompatibilitySeverity(a, b);
      if (severityDiff !== 0) return severityDiff;
      return a.label.localeCompare(b.label);
    });
  } catch (e) {
    error(e instanceof Error ? e.message : String(e));
  } finally {
    loadingUpdateWizard.value = false;
  }
}
</script>
