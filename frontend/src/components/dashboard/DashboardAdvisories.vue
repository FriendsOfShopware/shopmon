<template>
  <CardSection :icon="IconShield" :title="$t('dashboard.securityAdvisories')">
    <template #action>
      <span v-if="total > 0" class="text-xs text-muted-foreground">{{
        $t("dashboard.openCount", { count: total })
      }}</span>
    </template>

    <p v-if="items.length === 0" class="flex items-center gap-2 text-sm text-muted-foreground">
      <StatusIcon status="green" class="shrink-0" />
      {{ $t("dashboard.noOpenAdvisories") }}
    </p>
    <ul v-else class="-mx-2 space-y-0.5">
      <li v-for="advisory in items" :key="advisory.id">
        <RouterLink
          :to="{ name: 'account.advisories.detail', params: { id: advisory.id } }"
          class="flex items-center gap-2.5 rounded-lg px-2 py-2 text-sm transition-colors hover:bg-accent"
        >
          <span class="flex w-18 shrink-0"><SeverityBadge :severity="advisory.severity" /></span>
          <span class="min-w-0 flex-1 truncate" :title="advisory.title">{{ advisory.title }}</span>
          <span class="shrink-0 text-xs text-muted-foreground">{{
            $t(
              "dashboard.shopCount",
              { count: advisory.environmentIds.length },
              advisory.environmentIds.length,
            )
          }}</span>
          <icon-fa6-solid:chevron-right class="size-2.5 shrink-0 text-muted-foreground" />
        </RouterLink>
      </li>
    </ul>
  </CardSection>
</template>

<script setup lang="ts">
import { RouterLink } from "vue-router";
import type { DashboardAdvisory } from "@/api/generated";
import CardSection from "@/components/CardSection.vue";
import StatusIcon from "@/components/StatusIcon.vue";
import SeverityBadge from "@/components/advisories/SeverityBadge.vue";
import IconShield from "~icons/fa6-solid/shield-halved";

defineProps<{ items: DashboardAdvisory[]; total: number }>();
</script>
