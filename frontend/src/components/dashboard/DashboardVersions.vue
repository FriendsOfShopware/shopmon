<template>
  <CardSection :icon="IconCodeBranch" :title="title">
    <p v-if="versions.length === 0" class="text-sm text-muted-foreground">
      {{ $t("dashboard.noVersions") }}
    </p>
    <div v-else class="space-y-2">
      <div
        v-for="version in distribution"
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
              :style="{ width: `${(version.count / versions.length) * 100}%` }"
            />
          </div>
        </div>
        <span class="w-6 text-right text-xs tabular-nums text-muted-foreground">{{
          version.count
        }}</span>
      </div>
    </div>
  </CardSection>
</template>

<script setup lang="ts">
import { computed } from "vue";
import CardSection from "@/components/CardSection.vue";
import { Badge } from "@/components/ui/badge";
import IconCodeBranch from "~icons/fa6-solid/code-branch";

/** One entry per environment. */
const props = defineProps<{ title: string; versions: string[] }>();

const distribution = computed(() => {
  const counts = new Map<string, number>();
  for (const version of props.versions) counts.set(version, (counts.get(version) ?? 0) + 1);
  return Array.from(counts, ([version, count]) => ({ version, count })).sort(
    (a, b) => b.count - a.count,
  );
});
</script>
