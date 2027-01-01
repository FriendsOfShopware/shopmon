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
            <button
              type="button"
              class="flex w-full items-start gap-3 rounded-md px-2 py-3 text-left text-sm transition-colors hover:bg-accent"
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
                <span class="mt-0.5 block text-xs text-muted-foreground">{{ row.summary }}</span>
              </span>
              <icon-fa6-solid:chevron-right
                class="mt-1 size-2.5 shrink-0 text-muted-foreground transition-transform"
                :class="{ 'rotate-90': expanded.has(row.key) }"
              />
            </button>
            <div v-if="expanded.has(row.key)" class="space-y-4 px-2 pt-1 pb-5 pl-9 text-sm">
              <p v-if="row.explanation" class="max-w-prose">{{ row.explanation }}</p>
              <code
                v-if="row.command"
                class="block w-fit max-w-full overflow-x-auto rounded-md bg-muted px-3 py-2 text-xs whitespace-nowrap"
                >{{ row.command }}</code
              >
              <div v-if="row.task.advisories.length > 0">
                <h4 class="mb-1.5 text-xs text-muted-foreground">
                  {{ $t("dashboard.advisories") }}
                </h4>
                <ul class="space-y-1">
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
              </div>
              <div>
                <h4 class="mb-1.5 text-xs text-muted-foreground">
                  {{ $t("dashboard.affectedShops") }}
                </h4>
                <ul class="space-y-1">
                  <li
                    v-for="shop in row.shops.slice(0, MAX_SHOPS)"
                    :key="shop.id"
                    class="flex flex-wrap gap-x-3"
                  >
                    <RouterLink
                      :to="environmentLink(row.task.kind, shop.id)"
                      class="font-medium text-primary hover:underline"
                      >{{ shop.label }}</RouterLink
                    >
                    <span class="min-w-0 text-muted-foreground">{{
                      shop.findings.join(" · ")
                    }}</span>
                  </li>
                  <li v-if="row.shops.length > MAX_SHOPS" class="text-xs text-muted-foreground">
                    {{ $t("dashboard.moreShops", { count: row.shops.length - MAX_SHOPS }) }}
                  </li>
                </ul>
              </div>
            </div>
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
import type { AccountEnvironment, DashboardTask, DashboardTaskDetail } from "@/api/generated";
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
  runtimeUpdate: IconShield,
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
  const shops = new Map<number, { id: number; label: string; findings: string[] }>();
  for (const detail of task.details) {
    const id = detail.environmentId;
    // The environment list loads separately, so an id can still be unknown.
    const environment = props.environmentsById.get(id);
    const shop = shops.get(id) ?? {
      id,
      label: environment?.shopName ?? environment?.name ?? "…",
      findings: [],
    };
    shops.set(id, shop);
    const text = finding(task, detail);
    if (text) shop.findings.push(text);
  }
  const rows = [...shops.values()];
  const update = task.targetVersion ? `${task.subject}:^${task.targetVersion}` : task.subject;
  return {
    key: [
      task.kind,
      task.action,
      task.subject,
      task.targetVersion,
      // Without a target, two release lines of a library look the same.
      task.targetVersion ? "" : task.details[0]?.environmentId,
      task.action ? "" : task.checkId + task.message,
    ].join("|"),
    task,
    icon: ICONS[task.kind],
    title: title(task),
    summary: summary(task, rows),
    explanation: explanation(task),
    command:
      task.kind === "packageUpdate" ? `composer update "${update}" --with-all-dependencies` : "",
    shops: rows,
  };
}

/** Which shops, what is wrong there and what the task is good for. */
function summary(task: DashboardTask, shops: { label: string; findings: string[] }[]): string {
  const parts = [
    shops.length === 1
      ? shops[0].label
      : t("dashboard.shopCount", { count: shops.length }, shops.length),
  ];
  if (task.kind === "outage" && task.since) {
    parts.push(t("dashboard.downSince", { date: formatDateTime(task.since) }, shops.length));
  }
  if (shops.length === 1) {
    const [first, ...more] = shops[0].findings;
    if (first) parts.push(more.length > 0 ? `${first} (+${more.length})` : first);
  }
  const count = task.advisories.length;
  if (count > 0) {
    // Without a known fixed version, don't promise that an update closes them.
    const known = task.targetVersion !== null;
    parts.push(
      t(known ? "dashboard.closesAdvisories" : "dashboard.openAdvisories", { count }, count),
    );
  }
  return parts.join(" · ");
}

/** What is wrong in one shop, or "" when the title already says it. */
function finding(task: DashboardTask, { name, current, recommended }: DashboardTaskDetail): string {
  switch (task.kind) {
    case "extensionUpdates":
      return `${name} ${current} → ${recommended}`;
    case "tasks":
      return name;
    case "check":
      break;
    default:
      return current && t("dashboard.installed", { version: current });
  }
  if (task.action === "certificate") return t("dashboard.expires", { date: current });
  if (task.action === "shopwareSupport") {
    const date = /\d{4}-\d{2}-\d{2}/.exec(current)?.[0];
    return date ? t("dashboard.updatesEnd", { date }) : "";
  }
  // "enabled, should be disabled" only repeats the title of a known action.
  if (!name && task.action && !/\d/.test(current)) return "";
  if (!name && !current && !recommended) return "";
  const now = current || t("dashboard.valueNotSet");
  const value = recommended
    ? t("dashboard.valueNow", { current: now, recommended: limit(recommended) })
    : now;
  return name ? `${name}: ${value}` : value;
}

/** FroshTools writes limits as "min 20" and "max 10 mins". */
function limit(value: string): string {
  const [, kind, rest] = /^(min|max) (.+)$/.exec(value) ?? [];
  if (!kind) return value;
  return t(kind === "min" ? "dashboard.atLeast" : "dashboard.atMost", { value: rest });
}

function title(task: DashboardTask): string {
  const version = task.targetVersion;
  switch (task.kind) {
    case "check":
      return task.action ? t(`dashboard.action.${task.action}.title`) : checkMessage(task);
    case "extensionUpdates": {
      const count = new Set(task.details.map((detail) => detail.name)).size;
      return t("dashboard.task.extensionUpdates", { count }, count);
    }
    case "shopwareUpdate":
      return version
        ? t("dashboard.task.shopwareUpdate", { line: task.subject, version })
        : t("dashboard.task.shopwareUpgrade", { line: task.subject });
    case "runtimeUpdate":
      return t(version ? "dashboard.task.runtimeUpdateTo" : "dashboard.task.runtimeUpdate", {
        subject: task.subject,
        version,
      });
    case "packageUpdate":
      return t(version ? "dashboard.task.packageUpdateTo" : "dashboard.task.packageUpdate", {
        subject: task.subject,
        version,
      });
    default:
      return t(`dashboard.task.${task.kind}`, { version, subject: task.subject });
  }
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

function explanation(task: DashboardTask): string {
  if (task.kind === "check") return task.action ? t(`dashboard.action.${task.action}.help`) : "";
  if (task.kind === "shopwareUpdate" && !task.targetVersion) {
    return t("dashboard.taskHelp.shopwareUpgrade", { line: task.subject });
  }
  const key = `dashboard.taskHelp.${task.kind}`;
  return te(key, "en") ? t(key) : "";
}

function environmentLink(kind: DashboardTask["kind"], environmentId: number) {
  const section =
    kind === "extensionUpdates"
      ? "extensions"
      : kind === "tasks" || kind === "accounts"
        ? kind
        : "checks";
  const name =
    kind === "outage" || kind === "connection"
      ? "account.environments.detail"
      : `account.environments.detail.${section}`;
  return { name, params: { environmentId } };
}
</script>
