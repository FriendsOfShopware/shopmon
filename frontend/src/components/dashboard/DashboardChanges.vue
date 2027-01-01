<template>
  <CardSection :icon="IconClockRotateLeft" :title="$t('dashboard.lastChanges')">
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
</template>

<script setup lang="ts">
import { RouterLink } from "vue-router";
import type { AccountChangelog } from "@/api/generated";
import { sumChanges } from "@/helpers/changelogSummary";
import { formatDate } from "@/helpers/formatter";
import CardSection from "@/components/CardSection.vue";
import { Separator } from "@/components/ui/separator";
import IconClockRotateLeft from "~icons/fa6-solid/clock-rotate-left";

defineProps<{ changelogs: AccountChangelog[] }>();

function changelogTitle(log: AccountChangelog) {
  if (!log.environmentShopName) return log.environmentName;
  return `${log.environmentShopName} · ${log.environmentName}`;
}
</script>
