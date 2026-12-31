<template>
  <CardSection :icon="IconListCheck" :title="$t('dashboard.toDo')">
    <p v-if="tasks.length === 0" class="flex items-center gap-2 text-sm text-muted-foreground">
      <StatusIcon status="green" class="shrink-0" />
      {{ $t("dashboard.nothingToDo") }}
    </p>
    <div v-else class="space-y-5">
      <div v-for="group in groups" :key="group.urgency">
        <h3 class="mb-1 flex items-baseline gap-2 text-sm font-semibold">
          {{ $t(`dashboard.urgency.${group.urgency}`) }}
          <span class="text-xs font-normal text-muted-foreground">{{
            $t(`dashboard.urgencyHint.${group.urgency}`)
          }}</span>
        </h3>
        <p
          v-if="group.rows.length === 0"
          class="flex items-center gap-2 py-1 text-sm text-muted-foreground"
        >
          <StatusIcon status="green" class="shrink-0" />
          {{ $t("dashboard.nothingToday") }}
        </p>
        <ul v-else class="-mx-2 divide-y">
          <li v-for="row in group.rows" :key="row.key">
            <RouterLink
              v-if="row.task.kind === 'extensionUpdates'"
              :to="{ name: 'account.extension.list' }"
              :class="ROW_CLASSES"
            >
              <component
                :is="row.icon"
                class="mt-0.5 size-4 shrink-0"
                :class="URGENCY_CLASSES[group.urgency]"
              />
              <span class="min-w-0 flex-1 font-medium">{{ row.title }}</span>
              <icon-fa6-solid:chevron-right class="mt-1 size-2.5 shrink-0 text-muted-foreground" />
            </RouterLink>
            <template v-else>
              <button
                type="button"
                :class="ROW_CLASSES"
                :aria-expanded="expanded.has(row.key)"
                @click="toggle(row.key)"
              >
                <component
                  :is="row.icon"
                  class="mt-0.5 size-4 shrink-0"
                  :class="URGENCY_CLASSES[group.urgency]"
                />
                <span class="min-w-0 flex-1">
                  <span class="block font-medium">{{ row.title }}</span>
                  <span v-if="row.benefit" class="block text-xs text-muted-foreground">{{
                    row.benefit
                  }}</span>
                </span>
                <span class="max-w-40 shrink-0 truncate text-xs leading-5 text-muted-foreground">{{
                  row.where
                }}</span>
                <icon-fa6-solid:chevron-right
                  class="mt-1 size-2.5 shrink-0 text-muted-foreground transition-transform"
                  :class="{ 'rotate-90': expanded.has(row.key) }"
                />
              </button>
              <div v-if="expanded.has(row.key)" class="space-y-3 px-2 pb-3 pl-9 text-sm">
                <p v-if="row.explanation" class="text-muted-foreground">{{ row.explanation }}</p>
                <ul v-if="row.task.advisories.length > 0" class="space-y-1">
                  <li
                    v-for="advisory in row.task.advisories.slice(0, MAX_ADVISORIES)"
                    :key="advisory.id"
                  >
                    <RouterLink
                      :to="{ name: 'account.advisories.detail', params: { id: advisory.id } }"
                      class="flex items-center gap-2 hover:text-primary"
                    >
                      <span class="flex w-18 shrink-0"
                        ><SeverityBadge :severity="advisory.severity"
                      /></span>
                      <span class="min-w-0 truncate" :title="advisory.title">{{
                        advisory.title
                      }}</span>
                    </RouterLink>
                  </li>
                  <li
                    v-if="row.task.advisories.length > MAX_ADVISORIES"
                    class="text-xs text-muted-foreground"
                  >
                    {{
                      $t("dashboard.moreAdvisories", {
                        count: row.task.advisories.length - MAX_ADVISORIES,
                      })
                    }}
                  </li>
                </ul>
                <div class="flex flex-wrap gap-1.5">
                  <RouterLink
                    v-for="environment in row.environments.slice(0, MAX_SHOPS)"
                    :key="environment.id"
                    :to="environmentLink(row.task.kind, environment.id)"
                    class="rounded-md border px-2 py-0.5 text-xs transition-colors hover:border-primary/30 hover:text-primary"
                    >{{ environment.label }}</RouterLink
                  >
                  <span
                    v-if="row.environments.length > MAX_SHOPS"
                    class="px-2 py-0.5 text-xs text-muted-foreground"
                    >{{
                      $t("dashboard.moreShops", { count: row.environments.length - MAX_SHOPS })
                    }}</span
                  >
                </div>
              </div>
            </template>
          </li>
        </ul>
        <Button
          v-if="group.hidden > 0"
          variant="ghost"
          size="sm"
          class="mt-1 text-muted-foreground"
          @click="showLater = true"
          >{{ $t("dashboard.showMore", { count: group.hidden }) }}</Button
        >
      </div>
    </div>
  </CardSection>
</template>

<script setup lang="ts">
import { computed, reactive, ref, type Component } from "vue";
import { RouterLink } from "vue-router";
import { useI18n } from "vue-i18n";
import type { AccountEnvironment, DashboardTask } from "@/api/generated";
import { formatDateTime } from "@/helpers/formatter";
import { translateCheckMessage } from "@/helpers/i18n";
import CardSection from "@/components/CardSection.vue";
import SeverityBadge from "@/components/advisories/SeverityBadge.vue";
import StatusIcon from "@/components/StatusIcon.vue";
import { Button } from "@/components/ui/button";
import IconArrowUp from "~icons/fa6-solid/circle-arrow-up";
import IconClock from "~icons/fa6-solid/clock";
import IconListCheck from "~icons/fa6-solid/list-check";
import IconPlug from "~icons/fa6-solid/plug-circle-xmark";
import IconPower from "~icons/fa6-solid/power-off";
import IconShield from "~icons/fa6-solid/shield-halved";
import IconUser from "~icons/fa6-solid/user-shield";
import IconWrench from "~icons/fa6-solid/wrench";

type Urgency = DashboardTask["urgency"];

// Keep a task shared by hundreds of shops from filling the page.
const MAX_SHOPS = 30;
const MAX_ADVISORIES = 8;
// Tuning advice is long and rarely urgent, so it starts folded.
const MAX_LATER = 3;

const ROW_CLASSES =
  "flex w-full items-start gap-3 px-2 py-2.5 text-left text-sm transition-colors hover:bg-accent";
const URGENCY_CLASSES: Record<Urgency, string> = {
  today: "text-destructive",
  soon: "text-warning",
  later: "text-muted-foreground",
};
const ICONS: Record<DashboardTask["kind"], Component> = {
  outage: IconPower,
  connection: IconPlug,
  shopwareUpdate: IconShield,
  securityPluginInstall: IconShield,
  securityPluginUpdate: IconShield,
  packageUpdate: IconShield,
  check: IconWrench,
  tasks: IconClock,
  accounts: IconUser,
  extensionUpdates: IconArrowUp,
};

const props = defineProps<{
  tasks: DashboardTask[];
  environmentsById: Map<number, AccountEnvironment>;
}>();

const { t, te } = useI18n();
const showLater = ref(false);
const expanded = reactive(new Set<string>());

function toggle(key: string) {
  if (!expanded.delete(key)) expanded.add(key);
}

const groups = computed(() =>
  (["today", "soon", "later"] as const).flatMap((urgency) => {
    const tasks = props.tasks.filter((task) => task.urgency === urgency);
    // "Today" stays when it is empty: that is the answer people came for.
    if (tasks.length === 0 && urgency !== "today") return [];
    const shown = urgency === "later" && !showLater.value ? tasks.slice(0, MAX_LATER) : tasks;
    return [{ urgency, hidden: tasks.length - shown.length, rows: shown.map(toRow) }];
  }),
);

function toRow(task: DashboardTask) {
  const count = task.environmentIds.length;
  // The environment list loads separately, so an id can still be unknown.
  const environments = task.environmentIds.flatMap((id) => {
    const environment = props.environmentsById.get(id);
    return environment ? [{ id, label: environment.shopName ?? environment.name }] : [];
  });
  return {
    key: [
      task.kind,
      task.subject,
      task.targetVersion,
      task.checkId,
      task.messageKey,
      JSON.stringify(task.params),
      task.message,
    ].join("|"),
    task,
    icon: ICONS[task.kind],
    title: title(task),
    benefit: benefit(task),
    explanation: explanation(task),
    environments,
    where:
      environments.length === 1 && count === 1
        ? environments[0].label
        : t("dashboard.shopCount", { count }, count),
  };
}

/** The action to take for a check, when there is one better than its message. */
function checkAction(task: DashboardTask): string | null {
  const key = `dashboard.checkAction.${task.messageKey?.replace(/^check\./, "")}`;
  return task.messageKey && te(key, "en") ? t(key) : null;
}

function checkMessage(task: DashboardTask): string {
  return translateCheckMessage({
    id: task.checkId,
    level: "",
    message: task.message,
    messageKey: task.messageKey ?? "",
    params: task.params,
  });
}

function title(task: DashboardTask): string {
  const version = task.targetVersion;
  switch (task.kind) {
    case "check":
      return checkAction(task) ?? checkMessage(task);
    case "extensionUpdates":
      return t("dashboard.task.extensionUpdates", { count: task.count }, task.count);
    case "shopwareUpdate":
      return version
        ? t("dashboard.task.shopwareUpdate", { line: task.subject, version })
        : t("dashboard.task.shopwareUpgrade", { line: task.subject });
    default:
      return t(`dashboard.task.${task.kind}`, { version, package: task.subject });
  }
}

function benefit(task: DashboardTask): string {
  if (task.kind === "outage" && task.since) {
    const date = formatDateTime(task.since);
    return t("dashboard.downSince", { date }, task.environmentIds.length);
  }
  // Certificates of different shops only differ in this date.
  if (task.messageKey === "check.https.certificateExpiring") {
    return t("dashboard.expires", { date: task.params.expiresAt });
  }
  const count = task.advisories.length;
  if (count === 0) return "";
  // Without a known fixed version, don't promise that an update closes them.
  const known = task.targetVersion !== null;
  return t(known ? "dashboard.closesAdvisories" : "dashboard.openAdvisories", { count }, count);
}

function explanation(task: DashboardTask): string {
  if (task.kind === "check") return checkAction(task) ? checkMessage(task) : "";
  if (task.kind === "shopwareUpdate" && !task.targetVersion) {
    return t("dashboard.taskHelp.shopwareUpgrade", { line: task.subject });
  }
  const key = `dashboard.taskHelp.${task.kind}`;
  return te(key, "en") ? t(key) : "";
}

function environmentLink(kind: DashboardTask["kind"], environmentId: number) {
  const section = kind === "tasks" || kind === "accounts" ? kind : "checks";
  const name =
    kind === "outage" || kind === "connection"
      ? "account.environments.detail"
      : `account.environments.detail.${section}`;
  return { name, params: { environmentId } };
}
</script>
