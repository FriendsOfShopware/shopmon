<template>
  <StepLayout :title="title" :intro="intro" :aside-title="$t('onboarding.check.asideTitle')">
    <!-- Waiting -->
    <div v-if="state === 'waiting'" class="space-y-4" role="status">
      <ul class="space-y-2.5 text-sm">
        <li v-for="area in areas" :key="area.key" class="flex items-center gap-3">
          <component :is="area.icon" class="size-4 shrink-0 text-muted-foreground" />
          {{ $t(`onboarding.check.areas.${area.key}`) }}
        </li>
      </ul>
      <p class="flex items-center gap-2 text-sm text-muted-foreground">
        <icon-line-md:loading-twotone-loop class="size-4 shrink-0 text-primary" />
        {{ slow ? $t("onboarding.check.slow") : $t("onboarding.check.running") }}
      </p>
    </div>

    <!-- The shop was connected, but the check could not read it -->
    <Alert v-else-if="state === 'failed'" variant="destructive">
      <AlertTitle>{{ $t("onboarding.check.failedTitle") }}</AlertTitle>
      <AlertDescription>
        <p>{{ environment?.lastScrapedError }}</p>
        <div class="mt-2 flex flex-wrap gap-2">
          <Button size="sm" variant="outline" :disabled="retrying" @click="retry">{{
            $t("onboarding.check.retry")
          }}</Button>
          <Button size="sm" variant="outline" as-child>
            <RouterLink :to="{ name: 'account.environments.edit', params: { environmentId } }">{{
              $t("onboarding.check.editConnection")
            }}</RouterLink>
          </Button>
        </div>
      </AlertDescription>
    </Alert>

    <!-- Deleted, or no longer theirs to see -->
    <p v-else-if="state === 'gone'" class="text-sm">{{ $t("onboarding.check.gone") }}</p>

    <!-- What was found in their own shop -->
    <template v-else-if="environment">
      <dl class="grid grid-cols-3 divide-x overflow-hidden rounded-lg border text-center">
        <div v-for="fact in facts" :key="fact.label" class="px-2 py-3">
          <dd class="text-xl font-bold tabular-nums">{{ fact.value }}</dd>
          <dt class="text-xs text-muted-foreground">{{ fact.label }}</dt>
        </div>
      </dl>

      <div v-if="problems.length" class="overflow-hidden rounded-lg border text-sm">
        <div
          v-for="check in problems.slice(0, 3)"
          :key="check.id"
          class="flex items-start gap-3 border-b px-4 py-3 last:border-0"
        >
          <StatusIcon :status="check.level" class="mt-0.5 shrink-0" />
          <span class="min-w-0 wrap-break-word">{{ translateCheckMessage(check) }}</span>
        </div>
        <div v-if="problems.length > 3" class="bg-muted/50 px-4 py-2 text-muted-foreground">
          {{ $t("onboarding.check.more", { count: problems.length - 3 }, problems.length - 3) }}
        </div>
      </div>
    </template>

    <Button v-if="state === 'gone'" as-child>
      <RouterLink :to="{ name: 'account.dashboard' }">{{
        $t("onboarding.check.toDashboard")
      }}</RouterLink>
    </Button>
    <Button v-else :variant="state === 'done' ? 'default' : 'outline'" @click="$emit('next')">{{
      state === "done" ? $t("onboarding.check.next") : $t("onboarding.check.nextWithoutWaiting")
    }}</Button>

    <template #aside>
      <ul class="space-y-2.5">
        <li v-for="level in ['green', 'yellow', 'red'] as const" :key="level" class="flex gap-2">
          <StatusIcon :status="level" class="mt-0.5 shrink-0" />
          {{ $t(`onboarding.check.legend.${level}`) }}
        </li>
      </ul>
      <p>{{ $t("onboarding.check.ignore") }}</p>
      <p>{{ $t("onboarding.check.schedule") }}</p>
    </template>
  </StepLayout>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink } from "vue-router";
import { getEnvironment, refreshEnvironment, type EnvironmentDetail } from "@/api/generated";
import StatusIcon from "@/components/StatusIcon.vue";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { fetchAccountEnvironments } from "@/composables/useAccountEnvironments";
import { useAlert } from "@/composables/useAlert";
import { apiErrorMessage } from "@/helpers/apiError";
import { openChecks } from "@/helpers/environmentAttention";
import { translateCheckMessage } from "@/helpers/i18n";
import IconPlug from "~icons/fa6-solid/plug";
import IconShield from "~icons/fa6-solid/shield-halved";
import IconListCheck from "~icons/fa6-solid/list-check";
import IconGauge from "~icons/fa6-solid/gauge-high";
import StepLayout from "./StepLayout.vue";

const props = defineProps<{ environmentId: number }>();
defineEmits<{ next: [] }>();

const POLL_MS = 2000;
const SLOW_POLL_MS = 10_000;
const SLOW_AFTER_MS = 45_000;

const areas = [
  { key: "security", icon: IconShield },
  { key: "extensions", icon: IconPlug },
  { key: "tasks", icon: IconListCheck },
  { key: "configuration", icon: IconGauge },
] as const;

const { t } = useI18n();
const { error: showError } = useAlert();

const environment = ref<EnvironmentDetail | null>(null);
const slow = ref(false);
const retrying = ref(false);
const gone = ref(false);
// A retry waits for a result newer than the failed one.
const previousCheck = ref<string | null>(null);

const state = computed<"waiting" | "gone" | "failed" | "done">(() => {
  if (gone.value) return "gone";
  const checkedAt = environment.value?.lastScrapedAt;
  if (!checkedAt || checkedAt === previousCheck.value) return "waiting";
  return environment.value?.lastScrapedError ? "failed" : "done";
});

const problems = computed(() => (environment.value ? openChecks(environment.value) : []));
const title = computed(() => {
  if (state.value === "gone") return t("onboarding.check.goneTitle");
  if (state.value !== "done") return t("onboarding.check.title");
  return problems.value.length
    ? t("onboarding.check.foundTitle", { count: problems.value.length }, problems.value.length)
    : t("onboarding.check.healthyTitle");
});
const intro = computed(() => {
  if (state.value === "gone") return "";
  if (state.value !== "done") return t("onboarding.check.intro");
  if (!problems.value.length) return t("onboarding.check.healthyIntro");
  // "Nothing has to be fixed right now" would contradict a red finding.
  return problems.value.some((check) => check.level === "red")
    ? t("onboarding.check.urgentIntro")
    : t("onboarding.check.foundIntro");
});
const facts = computed(() => {
  const env = environment.value;
  if (!env) return [];
  return [
    { label: t("onboarding.check.shopware"), value: env.shopwareVersion },
    {
      label: t("onboarding.check.extensions"),
      value: (env.extensions ?? []).filter((extension) => extension.installed).length,
    },
    {
      label: t("onboarding.check.passed"),
      value: (env.checks ?? []).filter((check) => check.level === "green").length,
    },
  ];
});

let timer: ReturnType<typeof setTimeout> | undefined;
let stopped = false;
let startedAt = Date.now();

async function poll() {
  try {
    const { data, response } = await getEnvironment({
      path: { environmentId: props.environmentId },
    });
    if (stopped) return;
    if (response?.status === 403 || response?.status === 404) {
      gone.value = true;
      return;
    }
    if (data) environment.value = data;
  } catch {
    // Offline for a moment: the next round tries again.
    if (stopped) return;
  }
  if (state.value !== "waiting") {
    // The sidebar shows the status too.
    void fetchAccountEnvironments({ force: true });
    return;
  }
  slow.value = Date.now() - startedAt > SLOW_AFTER_MS;
  timer = setTimeout(poll, slow.value ? SLOW_POLL_MS : POLL_MS);
}

async function retry() {
  retrying.value = true;
  try {
    const { error } = await refreshEnvironment({ path: { environmentId: props.environmentId } });
    if (error) {
      showError(apiErrorMessage(error, t("onboarding.failed")));
      return;
    }
    previousCheck.value = environment.value?.lastScrapedAt ?? null;
    startedAt = Date.now();
    slow.value = false;
    void poll();
  } catch {
    showError(t("onboarding.failed"));
  } finally {
    retrying.value = false;
  }
}

void poll();
onUnmounted(() => {
  stopped = true;
  clearTimeout(timer);
});
</script>
