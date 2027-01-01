<template>
  <!-- Nothing connected yet: say what happens next instead of "No Shops" -->
  <div v-if="empty" class="rounded-xl border bg-card p-6 shadow-sm sm:p-8">
    <h2 class="text-xl font-semibold">{{ $t("dashboard.setup.title") }}</h2>
    <p class="mt-1 max-w-2xl text-muted-foreground">{{ $t("dashboard.setup.text") }}</p>
    <ol class="mt-6 grid gap-4 sm:grid-cols-3">
      <li v-for="(step, index) in ['connect', 'check', 'alerts'] as const" :key="step">
        <div
          class="flex size-7 items-center justify-center rounded-full bg-primary/10 text-sm font-bold text-primary"
        >
          {{ index + 1 }}
        </div>
        <p class="mt-2 font-medium">{{ $t(`dashboard.setup.${step}.title`) }}</p>
        <p class="mt-0.5 text-sm text-muted-foreground">
          {{ $t(`dashboard.setup.${step}.text`) }}
        </p>
      </li>
    </ol>
    <Button as-child class="mt-6">
      <RouterLink :to="{ name: 'account.onboarding' }">{{
        $t("dashboard.setup.start")
      }}</RouterLink>
    </Button>
  </div>

  <!-- Connected, but left the guide before the end -->
  <div
    v-else-if="unfinished"
    class="mb-4 flex flex-wrap items-center gap-3 rounded-xl border bg-card px-4 py-3 text-sm shadow-sm"
  >
    <icon-fa6-solid:bell class="size-4 shrink-0 text-primary" />
    <p class="min-w-0 flex-1 basis-60">
      {{ $t("dashboard.setup.unfinished", { name: unfinished.name }) }}
    </p>
    <Button as-child size="sm">
      <RouterLink
        :to="{
          name: 'account.onboarding',
          query: { environment: unfinished.environmentId, step: 'alerts' },
        }"
        >{{ $t("dashboard.setup.continue") }}</RouterLink
      >
    </Button>
    <Button size="sm" variant="ghost" @click="forget">{{ $t("dashboard.setup.dismiss") }}</Button>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { RouterLink } from "vue-router";
import { Button } from "@/components/ui/button";
import { useAccountEnvironments } from "@/composables/useAccountEnvironments";
import { useOnboarding } from "@/composables/useOnboarding";

defineProps<{ empty: boolean }>();

const { unfinished: remembered, forget } = useOnboarding();
const { environments } = useAccountEnvironments();

// The environment may have been deleted since.
const unfinished = computed(() =>
  environments.value.some((environment) => environment.id === remembered.value?.environmentId)
    ? remembered.value
    : null,
);
</script>
