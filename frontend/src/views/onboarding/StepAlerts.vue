<template>
  <StepLayout
    :title="$t('onboarding.alerts.title')"
    :intro="$t('onboarding.alerts.intro')"
    :aside-title="$t('onboarding.alerts.asideTitle')"
  >
    <ul class="grid gap-2.5 text-sm sm:grid-cols-2">
      <li v-for="event in events" :key="event.type" class="flex items-center gap-2.5">
        <component :is="event.icon" class="size-4 shrink-0 text-muted-foreground" />
        {{ $t(`settings.eventType.${event.type}`) }}
      </li>
    </ul>

    <p
      v-if="watching"
      class="flex items-center gap-2 rounded-lg bg-success/10 px-4 py-3 text-sm text-success"
      role="status"
    >
      <icon-fa6-solid:circle-check class="size-4 shrink-0" />
      <span class="min-w-0 wrap-anywhere">{{
        $t("onboarding.alerts.on", { email: session?.user.email ?? "" })
      }}</span>
    </p>

    <div class="flex flex-wrap gap-2">
      <Button v-if="!watching" :disabled="saving" @click="turnOn">
        <icon-line-md:loading-twotone-loop v-if="saving" class="size-3.5" />
        <icon-fa6-solid:bell v-else class="size-3.5" />
        {{ $t("onboarding.alerts.turnOn") }}
      </Button>
      <Button :variant="watching ? 'default' : 'ghost'" @click="finish()">{{
        watching ? $t("onboarding.alerts.finish") : $t("onboarding.alerts.finishWithout")
      }}</Button>
    </div>

    <div class="border-t pt-5">
      <h3 class="text-sm font-semibold">{{ $t("onboarding.alerts.nextTitle") }}</h3>
      <div class="mt-3 grid gap-3 sm:grid-cols-3">
        <button
          v-for="item in more"
          :key="item.key"
          type="button"
          class="rounded-lg border p-3 text-left text-sm transition-colors hover:bg-accent"
          @click="finish(item.to)"
        >
          <component :is="item.icon" class="mb-2 size-4 text-primary" />
          <span class="block font-medium">{{
            $t(`onboarding.alerts.more.${item.key}.title`)
          }}</span>
          <span class="mt-0.5 block text-xs leading-relaxed text-muted-foreground">{{
            $t(`onboarding.alerts.more.${item.key}.text`)
          }}</span>
        </button>
      </div>
    </div>

    <template #aside>
      <p>{{ $t("onboarding.alerts.asideChannels") }}</p>
      <p>{{ $t("onboarding.alerts.asideWatch") }}</p>
      <p>{{ $t("onboarding.alerts.asideUptime") }}</p>
    </template>
  </StepLayout>
</template>

<script setup lang="ts">
import { ref } from "vue";
import { useI18n } from "vue-i18n";
import { useRouter, type RouteLocationRaw } from "vue-router";
import { getEnvironment, subscribeToEnvironment } from "@/api/generated";
import { Button } from "@/components/ui/button";
import { useAlert } from "@/composables/useAlert";
import { useOnboarding } from "@/composables/useOnboarding";
import { useSession } from "@/composables/useSession";
import { apiErrorMessage } from "@/helpers/apiError";
import IconCertificate from "~icons/fa6-solid/certificate";
import IconCircleXmark from "~icons/fa6-solid/circle-xmark";
import IconCodeBranch from "~icons/fa6-solid/code-branch";
import IconRocket from "~icons/fa6-solid/rocket";
import IconShield from "~icons/fa6-solid/shield-halved";
import IconTriangle from "~icons/fa6-solid/triangle-exclamation";
import IconUsers from "~icons/fa6-solid/users";
import StepLayout from "./StepLayout.vue";

const props = defineProps<{ environmentId: number }>();

// The ones people care about first; the settings list them all.
const events = [
  { type: "uptime_down", icon: IconCircleXmark },
  { type: "status_degraded", icon: IconTriangle },
  { type: "advisory_detected", icon: IconShield },
  { type: "certificate_expiring", icon: IconCertificate },
] as const;

const params = { environmentId: props.environmentId };
const more = [
  { key: "team", icon: IconUsers, to: { name: "account.organizations.detail" } },
  { key: "speed", icon: IconRocket, to: { name: "account.environments.detail.sitespeed", params } },
  {
    key: "deployments",
    icon: IconCodeBranch,
    to: { name: "account.environments.detail.deployments", params },
  },
] as const;

const { t } = useI18n();
const router = useRouter();
const { session } = useSession();
const { forget } = useOnboarding();
const { error: showError } = useAlert();

const watching = ref(false);
const saving = ref(false);

// Somebody who comes back to this step may have turned them on already.
async function load() {
  try {
    const { data, error } = await getEnvironment({ path: params });
    if (error) showError(apiErrorMessage(error, t("onboarding.failed")));
    else if (data?.subscribed) watching.value = true;
  } catch {
    showError(t("onboarding.failed"));
  }
}
void load();

async function turnOn() {
  saving.value = true;
  try {
    const { error } = await subscribeToEnvironment({ path: params });
    if (error) showError(apiErrorMessage(error, t("onboarding.failed")));
    else watching.value = true;
  } catch {
    showError(t("onboarding.failed"));
  } finally {
    saving.value = false;
  }
}

function finish(to: RouteLocationRaw = { name: "account.environments.detail", params }) {
  forget();
  void router.push(to);
}
</script>
