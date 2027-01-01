<template>
  <div class="mx-auto max-w-5xl space-y-6">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold tracking-tight">{{ $t("onboarding.title") }}</h1>
        <p class="mt-1 text-sm text-muted-foreground">{{ $t("onboarding.subtitle") }}</p>
      </div>
      <Button v-if="activeOrganizationId" as-child variant="ghost" size="sm" class="max-sm:-ml-3">
        <RouterLink :to="{ name: 'account.dashboard' }">{{ $t("onboarding.later") }}</RouterLink>
      </Button>
    </div>

    <ol class="grid grid-cols-4 gap-2 sm:gap-3" :aria-label="$t('onboarding.progress')">
      <li
        v-for="(name, index) in steps"
        :key="name"
        class="border-t-4 pt-2 text-sm"
        :class="index <= current ? 'border-primary' : 'border-border text-muted-foreground'"
        :aria-current="index === current ? 'step' : undefined"
      >
        <span class="flex items-center gap-1.5" :class="{ 'font-semibold': index === current }">
          <icon-fa6-solid:check v-if="index < current" class="size-3 shrink-0 text-primary" />
          <span v-else class="tabular-nums">{{ index + 1 }}</span>
          <span class="max-sm:sr-only">{{ $t(`onboarding.steps.${name}`) }}</span>
        </span>
      </li>
    </ol>

    <StepOrganization v-if="step === 'organization'" />
    <StepShop v-else-if="step === 'shop'" @connected="onConnected" />
    <StepFirstCheck
      v-else-if="step === 'check'"
      :key="environmentId"
      :environment-id="environmentId"
      @next="goTo('alerts')"
    />
    <StepAlerts v-else :key="environmentId" :environment-id="environmentId" />
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import { Button } from "@/components/ui/button";
import { useOnboarding } from "@/composables/useOnboarding";
import { useSession } from "@/composables/useSession";
import StepAlerts from "./StepAlerts.vue";
import StepFirstCheck from "./StepFirstCheck.vue";
import StepOrganization from "./StepOrganization.vue";
import StepShop from "./StepShop.vue";

const steps = ["organization", "shop", "check", "alerts"] as const;
type Step = (typeof steps)[number];

const route = useRoute();
const router = useRouter();
const { activeOrganizationId } = useSession();
const { remember } = useOnboarding();

const environmentId = computed(() => Number(route.query.environment) || 0);

// The step follows from what exists, so a reload or the back button never
// lands on a step that can't be done.
const step = computed<Step>(() => {
  if (!activeOrganizationId.value) return "organization";
  if (!environmentId.value) return "shop";
  return route.query.step === "alerts" ? "alerts" : "check";
});
const current = computed(() => steps.indexOf(step.value));

async function onConnected(connected: { environmentId: number; name: string }) {
  remember({ organizationId: activeOrganizationId.value!, ...connected });
  await router.replace({
    name: "account.onboarding",
    query: { environment: connected.environmentId },
  });
}

function goTo(next: Step) {
  void router.push({
    name: "account.onboarding",
    query: { environment: environmentId.value, step: next },
  });
}
</script>
