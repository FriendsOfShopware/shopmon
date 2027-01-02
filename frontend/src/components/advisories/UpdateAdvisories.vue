<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink } from "vue-router";
import type { DashboardAdvisory } from "@/api/generated";
import SeverityBadge from "@/components/advisories/SeverityBadge.vue";
import { Button } from "@/components/ui/button";

const MAX_SHOWN = 3;

const props = defineProps<{ title: string; advisories: DashboardAdvisory[] }>();

const all = ref(false);
const shown = computed(() => (all.value ? props.advisories : props.advisories.slice(0, MAX_SHOWN)));
</script>

<template>
  <div>
    <h3 class="mb-2 text-xs text-muted-foreground">{{ title }}</h3>
    <ul class="space-y-1.5">
      <li v-for="advisory in shown" :key="advisory.id" class="flex items-start gap-2">
        <span class="flex w-18 shrink-0">
          <SeverityBadge :severity="advisory.severity" class="text-[10px]" />
        </span>
        <RouterLink
          :to="{ name: 'account.advisories.detail', params: { id: advisory.id } }"
          class="min-w-0 break-words hover:text-primary hover:underline"
        >
          {{ advisory.title }}
        </RouterLink>
      </li>
    </ul>
    <Button
      v-if="advisories.length > shown.length"
      variant="ghost"
      size="sm"
      class="mt-1 -ml-3 text-muted-foreground"
      @click="all = true"
    >
      {{ $t("advisories.updates.showMore", { count: advisories.length - shown.length }) }}
    </Button>
  </div>
</template>
