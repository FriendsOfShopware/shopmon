<template>
  <div class="shrink-0 xl:w-52">
    <!-- Not enough room next to the content: grouped dropdown -->
    <div class="xl:hidden">
      <Select :model-value="activeRoute" @update:model-value="onSelect">
        <SelectTrigger class="w-full" :aria-label="$t('nav.environmentTabs')">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectGroup v-for="group in groups" :key="group.key">
            <SelectLabel v-if="group.label">{{ group.label }}</SelectLabel>
            <SelectItem v-for="item in group.items" :key="item.route" :value="item.route">
              <span class="flex items-center gap-2">
                <component :is="item.icon" class="size-3.5" />
                {{ item.label }}
                <span v-if="item.count" :class="[badgeClass, toneClass[item.level]]">{{
                  item.count
                }}</span>
              </span>
            </SelectItem>
          </SelectGroup>
        </SelectContent>
      </Select>
    </div>

    <nav class="hidden space-y-4 xl:block" :aria-label="$t('nav.environmentTabs')">
      <div v-for="group in groups" :key="group.key" class="space-y-0.5">
        <div v-if="group.label" class="px-2.5 pb-1 text-xs font-medium text-muted-foreground">
          {{ group.label }}
        </div>
        <RouterLink
          v-for="item in group.items"
          :key="item.route"
          :to="{ name: item.route, params: { environmentId: route.params.environmentId } }"
          :class="[
            'flex items-center gap-2 rounded-md px-2.5 py-1.5 text-sm transition-colors',
            item.route === activeRoute
              ? 'bg-primary/10 font-medium text-primary'
              : 'text-foreground/80 hover:bg-accent hover:text-foreground',
          ]"
          :aria-current="item.route === activeRoute ? 'page' : undefined"
          active-class=""
          exact-active-class=""
        >
          <component :is="item.icon" class="size-3.5 shrink-0" />
          <span class="min-w-0 flex-1 truncate">{{ item.label }}</span>
          <span v-if="item.count" :class="[badgeClass, toneClass[item.level]]">{{
            item.count
          }}</span>
        </RouterLink>
      </div>
    </nav>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from "vue";
import { useRoute, useRouter } from "vue-router";
import { useI18n } from "vue-i18n";
import type { AcceptableValue } from "reka-ui";

import type { EnvironmentDetail } from "@/api/generated";
import {
  accountFindingsLevel,
  openChecks,
  outdatedExtensions,
  overdueTasks,
  type AttentionLevel,
} from "@/helpers/environmentAttention";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

import FaShop from "~icons/fa6-solid/shop";
import FaCircleCheck from "~icons/fa6-solid/circle-check";
import FaClockRotateLeft from "~icons/fa6-solid/clock-rotate-left";
import FaPlug from "~icons/fa6-solid/plug";
import FaUserShield from "~icons/fa6-solid/user-shield";
import FaListCheck from "~icons/fa6-solid/list-check";
import FaLayerGroup from "~icons/fa6-solid/layer-group";
import FaFileLines from "~icons/fa6-solid/file-lines";
import FaRocket from "~icons/fa6-solid/rocket";
import FaHeartPulse from "~icons/fa6-solid/heart-pulse";
import FaFileWaveform from "~icons/fa6-solid/file-waveform";
import FaCodeBranch from "~icons/fa6-solid/code-branch";

interface NavItem {
  route: string;
  label: string;
  icon: Component;
  /** Open problems in this section, not how many entries it lists. */
  count: number;
  level: AttentionLevel;
}

const props = defineProps<{
  environment: EnvironmentDetail;
  showLogs: boolean;
  showSitespeed: boolean;
}>();

const route = useRoute();
const router = useRouter();
const { t } = useI18n();

const OVERVIEW = "account.environments.detail";

const badgeClass =
  "min-w-5 shrink-0 rounded-full px-1.5 text-center text-xs font-medium tabular-nums";
const toneClass: Record<AttentionLevel, string> = {
  red: "bg-destructive/15 text-destructive",
  yellow: "bg-warning/15 text-warning",
  info: "bg-info/15 text-info",
};

function item(
  name: string,
  label: string,
  icon: Component,
  count = 0,
  level: AttentionLevel = "yellow",
): NavItem {
  return { route: name ? `${OVERVIEW}.${name}` : OVERVIEW, label, icon, count, level };
}

const groups = computed<{ key: string; label: string; items: NavItem[] }[]>(() => {
  const environment = props.environment;
  const checks = openChecks(environment);

  return [
    { key: "overview", label: "", items: [item("", t("nav.overview"), FaShop)] },
    {
      key: "health",
      label: t("nav.health"),
      items: [
        item(
          "checks",
          t("nav.checks"),
          FaCircleCheck,
          checks.length,
          checks[0]?.level === "red" ? "red" : "yellow",
        ),
        item(
          "uptime",
          t("nav.uptime"),
          FaHeartPulse,
          environment.uptime?.status === "down" ? 1 : 0,
          "red",
        ),
        item("statusHistory", t("nav.statusHistory"), FaClockRotateLeft),
        ...(props.showSitespeed ? [item("sitespeed", t("nav.sitespeed"), FaRocket)] : []),
      ],
    },
    {
      key: "system",
      label: t("nav.system"),
      items: [
        item(
          "extensions",
          t("nav.extensions"),
          FaPlug,
          outdatedExtensions(environment).length,
          "info",
        ),
        item(
          "accounts",
          t("nav.accounts"),
          FaUserShield,
          environment.openAccountFindings ?? 0,
          accountFindingsLevel(environment),
        ),
        item("tasks", t("nav.scheduledTasks"), FaListCheck, overdueTasks(environment).length),
        item("queue", t("nav.queue"), FaLayerGroup),
        ...(props.showLogs ? [item("logs", t("nav.logs"), FaFileLines)] : []),
      ],
    },
    {
      key: "changes",
      label: t("nav.changes"),
      items: [
        item("changelog", t("nav.changelog"), FaFileWaveform),
        item("deployments", t("nav.deployments"), FaCodeBranch),
      ],
    },
  ];
});

const activeRoute = computed(() => {
  // A single deployment belongs to the deployments section.
  if (route.name === `${OVERVIEW}.deployment`) return `${OVERVIEW}.deployments`;
  const items = groups.value.flatMap((group) => group.items);
  return items.find((entry) => entry.route === route.name)?.route ?? OVERVIEW;
});

function onSelect(value: AcceptableValue) {
  if (typeof value !== "string") return;
  void router.push({ name: value, params: { environmentId: route.params.environmentId } });
}
</script>
