<template>
  <div v-if="environment" class="space-y-4">
    <!-- Breadcrumb -->
    <Breadcrumbs :items="breadcrumbItems" />

    <!-- Environment header strip -->
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div class="flex items-center gap-3">
        <div
          class="flex size-10 shrink-0 items-center justify-center overflow-hidden rounded-xl border bg-muted"
        >
          <img
            v-if="environment.favicon"
            :src="environment.favicon"
            class="size-full object-cover"
            alt=""
          />
          <icon-fa6-solid:image v-else class="size-4 text-muted-foreground" />
        </div>
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <!-- Environment switcher -->
            <DropdownMenu v-if="siblingEnvironments.length > 1">
              <DropdownMenuTrigger
                class="group flex items-center gap-1.5 rounded-md px-1 -ml-1 hover:bg-accent transition-colors"
              >
                <h1 class="truncate text-xl font-bold">{{ environment.name }}</h1>
                <StatusIcon :status="environment.status" />
                <icon-fa6-solid:chevron-down
                  class="size-2.5 text-muted-foreground transition-transform group-data-[state=open]:rotate-180"
                />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" class="w-64">
                <DropdownMenuLabel>{{ $t("environment.switchEnvironment") }}</DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  v-for="env in siblingEnvironments"
                  :key="env.id"
                  :class="{ 'bg-accent': env.id === environment.id }"
                  @click="
                    $router.push({
                      name: currentTabRoute,
                      params: { environmentId: env.id },
                    })
                  "
                >
                  <div class="flex items-center gap-2.5 w-full">
                    <img
                      v-if="env.favicon"
                      :src="env.favicon"
                      alt=""
                      class="size-4 shrink-0 rounded"
                    />
                    <icon-fa6-solid:earth-americas
                      v-else
                      class="size-3.5 shrink-0 text-muted-foreground/50"
                    />
                    <span class="flex-1 truncate">{{ env.name }}</span>
                    <StatusIcon :status="env.status" />
                  </div>
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
            <!-- No switcher if only 1 environment -->
            <template v-else>
              <h1 class="truncate text-xl font-bold">{{ environment.name }}</h1>
              <StatusIcon :status="environment.status" />
            </template>
          </div>
          <div class="flex items-center gap-2 text-sm text-muted-foreground">
            <span class="truncate">{{ environment.shopName || environment.organizationName }}</span>
            <template v-if="environmentHost">
              <span class="text-border">/</span>
              <a
                :href="environment.url"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex min-h-6 items-center truncate hover:text-primary"
                >{{ environmentHost }}</a
              >
            </template>
          </div>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="sm" as-child>
          <a :href="environment.url" target="_blank" rel="noopener noreferrer">
            <icon-fa6-solid:store class="mr-1.5 size-3" />
            {{ $t("environment.storefront") }}
          </a>
        </Button>
        <Button variant="outline" size="sm" as-child>
          <a :href="(environment.url ?? '') + '/admin'" target="_blank" rel="noopener noreferrer">
            <icon-fa6-solid:user-gear class="mr-1.5 size-3" />
            {{ $t("environment.admin") }}
          </a>
        </Button>

        <Button size="sm" :disabled="isRefreshing" @click="showEnvironmentRefreshModal = true">
          <icon-fa6-solid:rotate :class="['mr-1.5 size-3', { 'animate-spin': isRefreshing }]" />
          {{ $t("common.refresh") }}
        </Button>

        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <Button
              variant="outline"
              size="icon"
              class="size-8"
              :aria-label="$t('environment.moreActions')"
            >
              <icon-fa6-solid:ellipsis-vertical
                :class="['size-3.5', { 'animate-pulse': isCacheClearing || isSubscribing }]"
              />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" class="w-64">
            <DropdownMenuItem @click="showNotificationModal = true">
              <icon-fa6-solid:bell v-if="isSubscribed" class="mr-2 size-3.5" />
              <icon-fa6-regular:bell v-else class="mr-2 size-3.5" />
              {{ $t("environment.notificationSettings") }}
            </DropdownMenuItem>
            <DropdownMenuItem :disabled="isCacheClearing" @click="onCacheClear">
              <icon-ic:baseline-cleaning-services class="mr-2 size-3.5" />
              {{ $t("environment.clearCache") }}
            </DropdownMenuItem>
            <template v-if="environment.shopId">
              <DropdownMenuSeparator />
              <DropdownMenuItem
                @click="
                  $router.push({
                    name: 'account.shops.edit',
                    params: { shopId: environment.shopId },
                  })
                "
              >
                <icon-fa6-solid:pencil class="mr-2 size-3.5" />
                {{ $t("nav.editShop") }}
              </DropdownMenuItem>
            </template>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </div>

    <!-- Refresh issues banner -->
    <Alert
      v-if="environment.scrapeIssues?.length"
      variant="destructive"
      class="border-destructive/30 bg-destructive/10"
    >
      <CircleX class="size-4" />
      <AlertTitle>{{ $t("environment.scrapeIssuesTitle") }}</AlertTitle>
      <AlertDescription>
        <ul class="list-disc space-y-1 pl-4">
          <li v-for="issue in environment.scrapeIssues" :key="issue.key">
            {{ translateScrapeIssue(issue) }}
          </li>
        </ul>
      </AlertDescription>
    </Alert>

    <!-- Error banner (legacy rows without recorded scrape issues yet) -->
    <Alert
      v-else-if="environment.lastScrapedError"
      variant="destructive"
      class="border-destructive/30 bg-destructive/10"
    >
      <CircleX class="size-4" />
      <AlertDescription>
        {{ $t("environment.autoUpdateDisabled") }}
      </AlertDescription>
    </Alert>

    <!-- Section menu + page content -->
    <div
      v-if="environment.lastScrapedAt"
      class="space-y-4 xl:flex xl:gap-6 xl:space-y-0 xl:border-t xl:pt-4"
    >
      <EnvironmentNav
        :environment="environment"
        :show-logs="canReadLogs"
        :show-sitespeed="instanceConfig?.sitespeedEnabled !== false"
      />
      <div class="min-w-0 flex-1">
        <RouterView />
      </div>
    </div>

    <!-- Uptime checks run without a scrape, so their page works before the first refresh. -->
    <div v-else-if="isUptimeRoute" class="xl:border-t xl:pt-4">
      <RouterView />
    </div>
    <div
      v-else-if="environment.uptime"
      class="flex flex-wrap items-center gap-3 rounded-xl border px-4 py-3 text-sm"
      data-test="uptime-before-scrape"
    >
      <span class="text-muted-foreground">{{ $t("uptime.openUptime") }}</span>
      <Button as-child size="sm" variant="outline">
        <RouterLink
          :to="{
            name: 'account.environments.detail.uptime',
            params: { environmentId: route.params.environmentId },
          }"
        >
          {{ $t("nav.uptime") }}
        </RouterLink>
      </Button>
    </div>

    <!-- Refresh modal -->
    <Dialog
      :open="showEnvironmentRefreshModal"
      @update:open="(v: boolean) => !v && (showEnvironmentRefreshModal = false)"
    >
      <DialogContent class="max-w-md">
        <DialogHeader>
          <div class="flex items-start gap-3">
            <FaRotate class="mt-0.5 size-5 shrink-0 text-info" aria-hidden="true" />
            <DialogTitle>{{
              $t("environment.refreshTitle", { name: environment.name })
            }}</DialogTitle>
          </div>
        </DialogHeader>
        <template v-if="instanceConfig?.sitespeedEnabled !== false">
          <DialogDescription>{{ $t("environment.pagespeedQuestion") }}</DialogDescription>
          <DialogFooter>
            <Button variant="destructive" @click="onRefresh(false)">{{ $t("common.no") }}</Button>
            <Button @click="onRefresh(true)">{{ $t("common.yes") }}</Button>
          </DialogFooter>
        </template>
        <template v-else>
          <DialogDescription>{{ $t("environment.refreshDescription") }}</DialogDescription>
          <DialogFooter>
            <Button variant="outline" @click="showEnvironmentRefreshModal = false">{{
              $t("common.cancel")
            }}</Button>
            <Button @click="onRefresh(false)">{{ $t("common.refresh") }}</Button>
          </DialogFooter>
        </template>
      </DialogContent>
    </Dialog>

    <EnvironmentNotificationModal v-model:open="showNotificationModal" />
  </div>
</template>

<script setup lang="ts">
import { useRoute } from "vue-router";
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import { useEnvironmentDetail } from "@/composables/useEnvironmentDetail";
import { useAccountEnvironments } from "@/composables/useAccountEnvironments";
import { useCanManageOrganization } from "@/composables/useCanManageOrganization";
import { useInstanceConfig } from "@/composables/useInstanceConfig";
import Breadcrumbs from "@/components/layout/Breadcrumbs.vue";
import StatusIcon from "@/components/StatusIcon.vue";
import EnvironmentNav from "@/components/environment/EnvironmentNav.vue";
import EnvironmentNotificationModal from "@/components/EnvironmentNotificationModal.vue";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { translateScrapeIssue } from "@/helpers/i18n";
import { CircleX } from "lucide-vue-next";
import type { BreadcrumbItem } from "@/components/layout/breadcrumbs";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Button } from "@/components/ui/button";
import FaRotate from "~icons/fa6-solid/rotate";

const route = useRoute();
const isUptimeRoute = computed(() => route.name === "account.environments.detail.uptime");
const { t } = useI18n();

const {
  environment,
  isRefreshing,
  isCacheClearing,
  isSubscribed,
  isSubscribing,
  showEnvironmentRefreshModal,
  onRefresh,
  onCacheClear,
} = useEnvironmentDetail();

const { environments: allEnvironments } = useAccountEnvironments();
const { config: instanceConfig } = useInstanceConfig();
// Logs can contain personal data, so the API only serves owners and admins.
const canReadLogs = useCanManageOrganization(() => environment.value?.organizationId);

const showNotificationModal = ref(false);

// Environments in the same project (same shopId)
const siblingEnvironments = computed(() => {
  if (!environment.value?.shopId) return [];
  return allEnvironments.value.filter((e) => e.shopId === environment.value!.shopId);
});

// Keep the user on the same section when switching environments
const currentTabRoute = computed(() => {
  const name = route.name as string;
  // If on a sub-detail page (e.g. deployment/:id), go to the parent list
  if (name === "account.environments.detail.deployment")
    return "account.environments.detail.deployments";
  // If it's a known tab route, keep it
  if (name.startsWith("account.environments.detail")) return name;
  return "account.environments.detail";
});

const environmentHost = computed(() => {
  if (!environment.value?.url) return "";
  try {
    return new URL(environment.value.url).host;
  } catch {
    return environment.value.url;
  }
});

const breadcrumbItems = computed<BreadcrumbItem[]>(() => {
  if (!environment.value) return [];

  const currentRouteTitle = (() => {
    const titleKey = route.meta.titleKey;
    return typeof titleKey === "string" ? t(titleKey) : "";
  })();

  const items: BreadcrumbItem[] = [
    {
      label: environment.value.organizationName,
      to: {
        name: "account.organizations.detail",
      },
    },
  ];

  if (environment.value.shopName && environment.value.shopId) {
    items.push({
      label: environment.value.shopName,
      to: {
        name: "account.shops.edit",
        params: { shopId: environment.value.shopId },
      },
    });
  }

  const isOverview = route.name === "account.environments.detail";

  items.push({
    label: environment.value.name,
    to: isOverview
      ? undefined
      : {
          name: "account.environments.detail",
          params: {
            environmentId: route.params.environmentId,
          },
        },
  });

  if (!isOverview && currentRouteTitle) {
    items.push({ label: currentRouteTitle });
  }

  return items;
});
</script>
