<template>
  <CardSection :icon="IconListCheck" :title="$t('dashboard.needsAttention')">
    <template #action>
      <span v-if="total > 0" class="text-xs text-muted-foreground">{{
        $t("dashboard.openCount", { count: total })
      }}</span>
    </template>

    <p v-if="items.length === 0" class="flex items-center gap-2 text-sm text-muted-foreground">
      <StatusIcon status="green" class="shrink-0" />
      {{ $t("dashboard.nothingNeedsAttention") }}
    </p>
    <ul v-else class="-mx-2 space-y-0.5">
      <li v-for="row in rows" :key="row.key">
        <component
          :is="row.environments.length === 1 ? RouterLink : 'button'"
          v-bind="
            row.environments.length === 1
              ? { to: environmentLink(row.kind, row.environments[0].id) }
              : { type: 'button', 'aria-expanded': expanded === row.key }
          "
          class="flex w-full items-center gap-2.5 rounded-lg px-2 py-2 text-left text-sm transition-colors hover:bg-accent"
          @click="toggle(row)"
        >
          <StatusIcon :status="row.level" class="shrink-0" />
          <span class="min-w-0 flex-1 truncate" :title="row.message">{{ row.message }}</span>
          <span class="max-w-40 shrink-0 truncate text-xs text-muted-foreground">{{
            row.environments.length === 1
              ? row.environments[0].label
              : $t("dashboard.shopCount", { count: row.count }, row.count)
          }}</span>
          <icon-fa6-solid:chevron-right
            class="size-2.5 shrink-0 text-muted-foreground transition-transform"
            :class="{ 'rotate-90': expanded === row.key }"
          />
        </component>
        <div v-if="expanded === row.key" class="flex flex-wrap gap-1.5 px-2 pb-2 pl-8.5">
          <RouterLink
            v-for="environment in row.environments.slice(0, MAX_EXPANDED)"
            :key="environment.id"
            :to="environmentLink(row.kind, environment.id)"
            class="rounded-md border px-2 py-0.5 text-xs transition-colors hover:border-primary/30 hover:text-primary"
            >{{ environment.label }}</RouterLink
          >
          <span
            v-if="row.environments.length > MAX_EXPANDED"
            class="px-2 py-0.5 text-xs text-muted-foreground"
            >{{
              $t("dashboard.moreShops", { count: row.environments.length - MAX_EXPANDED })
            }}</span
          >
        </div>
      </li>
    </ul>
  </CardSection>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink } from "vue-router";
import { useI18n } from "vue-i18n";
import type { AccountEnvironment, DashboardAttentionItem } from "@/api/generated";
import { translateCheckMessage } from "@/helpers/i18n";
import CardSection from "@/components/CardSection.vue";
import StatusIcon from "@/components/StatusIcon.vue";
import IconListCheck from "~icons/fa6-solid/list-check";

// Keeps a problem shared by hundreds of shops from filling the page.
const MAX_EXPANDED = 30;

const props = defineProps<{
  items: DashboardAttentionItem[];
  total: number;
  environmentsById: Map<number, AccountEnvironment>;
}>();

const { t } = useI18n();
const expanded = ref<string | null>(null);

const rows = computed(() =>
  props.items.map((item, index) => ({
    key: `${item.kind}:${item.checkId}:${index}`,
    kind: item.kind,
    level: item.level,
    message: message(item),
    count: item.environmentIds.length,
    // The environment list loads separately, so an id can still be unknown.
    environments: item.environmentIds.flatMap((id) => {
      const environment = props.environmentsById.get(id);
      return environment ? [{ id, label: environment.shopName ?? environment.name }] : [];
    }),
  })),
);

function message(item: DashboardAttentionItem): string {
  if (item.kind === "tasks") return t("dashboard.overdueTasks");
  if (item.kind === "accounts") return t("dashboard.accountFindings");
  return translateCheckMessage({ ...item, id: item.checkId, messageKey: item.messageKey ?? "" });
}

function environmentLink(kind: DashboardAttentionItem["kind"], environmentId: number) {
  const section = kind === "check" ? "checks" : kind;
  return { name: `account.environments.detail.${section}`, params: { environmentId } };
}

function toggle(row: { key: string; environments: unknown[] }) {
  if (row.environments.length === 1) return;
  expanded.value = expanded.value === row.key ? null : row.key;
}
</script>
