<template>
  <StepLayout
    :title="$t('onboarding.shop.title')"
    :intro="manual ? $t('onboarding.shop.introManual') : $t('onboarding.shop.intro')"
    :aside-title="$t('onboarding.shop.asideTitle')"
  >
    <form class="space-y-5" @submit.prevent="submit">
      <template v-if="!manual">
        <ol class="space-y-4 text-sm">
          <li class="flex gap-3">
            <span :class="numberClass">1</span>
            <div>
              <p class="font-medium">{{ $t("onboarding.shop.installTitle") }}</p>
              <i18n-t
                keypath="onboarding.shop.installText"
                tag="p"
                class="mt-0.5 text-muted-foreground"
                scope="global"
              >
                <template #link>
                  <a
                    href="https://store.shopware.com/en/frosh12599847132f/tools.html"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="text-primary hover:underline"
                    >FroshTools</a
                  >
                </template>
                <template #older>
                  <a
                    href="https://store.shopware.com/en/frosh99285362831f/shopmon.html"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="text-primary hover:underline"
                    >FroshShopmon</a
                  >
                </template>
              </i18n-t>
            </div>
          </li>
          <li class="flex gap-3">
            <span :class="numberClass">2</span>
            <div>
              <p class="font-medium">{{ $t("onboarding.shop.createTitle") }}</p>
              <p class="mt-0.5 text-muted-foreground">{{ $t("onboarding.shop.createText") }}</p>
            </div>
          </li>
          <li class="flex gap-3">
            <span :class="numberClass">3</span>
            <div class="min-w-0 flex-1">
              <Label for="setup-code" class="leading-normal">{{
                $t("onboarding.shop.pasteTitle")
              }}</Label>
              <Textarea
                id="setup-code"
                v-model="code"
                rows="3"
                class="mt-2 font-mono text-xs break-all"
                placeholder="eyJ1cmwiOiJodHRwczovL215LXNob3AuZXhhbXBsZS5jb20i…"
                autocomplete="off"
                spellcheck="false"
                :aria-invalid="codeInvalid"
                aria-describedby="setup-code-status"
              />
              <p id="setup-code-status" class="mt-2 min-h-5" aria-live="polite">
                <span v-if="codeInvalid" class="text-destructive">{{
                  $t("onboarding.shop.codeInvalid")
                }}</span>
                <span v-else-if="code.trim()" class="flex items-center gap-1.5 text-success">
                  <icon-fa6-solid:circle-check class="size-3.5 shrink-0" />
                  <span class="min-w-0 break-all">{{
                    $t("onboarding.shop.codeFound", { url })
                  }}</span>
                </span>
              </p>
            </div>
          </li>
        </ol>
      </template>

      <template v-else>
        <i18n-t
          keypath="onboarding.shop.manualText"
          tag="p"
          class="text-sm text-muted-foreground"
          scope="global"
        >
          <template #permissions>
            <a
              href="https://github.com/FriendsOfShopware/FroshShopmon?tab=readme-ov-file#permissions"
              target="_blank"
              rel="noopener noreferrer"
              class="text-primary hover:underline"
              >{{ $t("onboarding.shop.permissions") }}</a
            >
          </template>
        </i18n-t>
        <div class="space-y-2">
          <Label for="shop-url">{{ $t("onboarding.shop.url") }}</Label>
          <Input id="shop-url" v-model="url" type="url" placeholder="https://my-shop.example.com" />
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class="space-y-2">
            <Label for="client-id">{{ $t("onboarding.shop.clientId") }}</Label>
            <Input id="client-id" v-model="clientId" autocomplete="off" />
          </div>
          <div class="space-y-2">
            <Label for="client-secret">{{ $t("onboarding.shop.clientSecret") }}</Label>
            <Input
              id="client-secret"
              v-model="clientSecret"
              type="password"
              autocomplete="new-password"
            />
          </div>
        </div>
      </template>

      <!-- Names only matter once there is a shop to name. -->
      <div v-if="hasCredentials" class="grid gap-4 border-t pt-5 sm:grid-cols-2">
        <div class="space-y-2">
          <Label for="shop-name">{{ $t("onboarding.shop.name") }}</Label>
          <Input id="shop-name" v-model="name" required />
          <p class="text-xs text-muted-foreground">{{ $t("onboarding.shop.nameHint") }}</p>
        </div>
        <div class="space-y-2">
          <Label for="environment-name">{{ $t("environment.environmentName") }}</Label>
          <Input id="environment-name" v-model="environmentName" required />
          <p class="text-xs text-muted-foreground">{{ $t("onboarding.shop.environmentHint") }}</p>
        </div>
      </div>

      <Alert v-if="failure" variant="destructive">
        <AlertTitle>{{ $t("onboarding.shop.failedTitle") }}</AlertTitle>
        <AlertDescription>
          <p>{{ failure }}</p>
          <p>
            {{ rejected ? $t("onboarding.shop.failedHint") : $t("onboarding.shop.unclearHint") }}
          </p>
        </AlertDescription>
      </Alert>

      <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Button type="submit" :disabled="submitting || !complete">
          <icon-line-md:loading-twotone-loop v-if="submitting" class="size-3.5" />
          {{ submitting ? $t("onboarding.shop.connecting") : $t("onboarding.shop.submit") }}
        </Button>
        <Button type="button" variant="link" class="px-0" @click="switchMethod">{{
          manual ? $t("onboarding.shop.useCode") : $t("onboarding.shop.useKeys")
        }}</Button>
      </div>
    </form>

    <template #aside>
      <ul class="space-y-2.5">
        <li v-for="key in ['reads', 'acts'] as const" :key="key" class="flex gap-2">
          <icon-fa6-solid:check class="mt-1 size-3 shrink-0 text-success" />
          {{ $t(`onboarding.shop.${key}`) }}
        </li>
        <li class="flex gap-2">
          <icon-fa6-solid:xmark class="mt-1 size-3 shrink-0" />
          {{ $t("onboarding.shop.never") }}
        </li>
        <li class="flex gap-2">
          <icon-fa6-solid:lock class="mt-1 size-3 shrink-0" />
          {{ $t("onboarding.shop.encrypted") }}
        </li>
      </ul>
    </template>
  </StepLayout>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { createShop } from "@/api/generated";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { fetchAccountEnvironments } from "@/composables/useAccountEnvironments";
import { fetchAccountShops } from "@/composables/useAccountShops";
import { useOnboarding } from "@/composables/useOnboarding";
import { useSession } from "@/composables/useSession";
import { apiErrorMessage } from "@/helpers/apiError";
import { parsePluginData } from "@/helpers/pluginData";
import StepLayout from "./StepLayout.vue";

const emit = defineEmits<{ connected: [environmentId: number] }>();

const numberClass =
  "flex size-6 shrink-0 items-center justify-center rounded-full bg-primary/10 text-xs font-bold text-primary";

const { t } = useI18n();
const { activeOrganizationId } = useSession();
const { remember } = useOnboarding();

const manual = ref(false);
const code = ref("");
const codeInvalid = ref(false);
const url = ref("");
const clientId = ref("");
const clientSecret = ref("");
const name = ref("");
const environmentName = ref(t("environment.exampleProduction"));
const failure = ref("");
// Whether the API said no. Without an answer the shop may exist all the same.
const rejected = ref(false);
const submitting = ref(false);

function hostOf(value: string): string {
  try {
    const parsed = new URL(value.trim());
    return /^https?:$/.test(parsed.protocol) ? parsed.hostname.replace(/^www\./, "") : "";
  } catch {
    return "";
  }
}

const hasCredentials = computed(
  () => !!hostOf(url.value) && !!clientId.value.trim() && !!clientSecret.value.trim(),
);
const complete = computed(
  () => hasCredentials.value && !!name.value.trim() && !!environmentName.value.trim(),
);

// Read the code as soon as it is pasted, so a wrong one shows here and not
// after a round trip to the shop.
watch(code, (value) => {
  codeInvalid.value = false;
  url.value = clientId.value = clientSecret.value = "";
  if (!value.trim()) return;
  try {
    const data = parsePluginData(value);
    url.value = data.url;
    clientId.value = data.clientId;
    clientSecret.value = data.clientSecret;
    codeInvalid.value = !hostOf(data.url);
  } catch {
    codeInvalid.value = true;
  }
});

// Suggest the host as the name until somebody types their own.
watch(url, (value, previous) => {
  if (!name.value || name.value === hostOf(previous)) name.value = hostOf(value);
});

function switchMethod() {
  manual.value = !manual.value;
  failure.value = "";
  // Coming back to the code must not leave hand-typed keys behind it.
  if (!manual.value) {
    code.value = "";
    url.value = clientId.value = clientSecret.value = "";
  }
}

async function submit() {
  if (!complete.value || submitting.value) return;
  submitting.value = true;
  failure.value = "";
  rejected.value = false;
  const organizationId = activeOrganizationId.value!;
  try {
    const { data, error, response } = await createShop({
      path: { orgId: organizationId },
      body: {
        name: name.value.trim(),
        environmentName: environmentName.value.trim(),
        environmentUrl: url.value.trim().replace(/\/+$/, ""),
        clientId: clientId.value.trim(),
        clientSecret: clientSecret.value.trim(),
      },
    });
    if (error || !data?.defaultEnvironmentId) {
      rejected.value = !!response && response.status >= 400 && response.status < 500;
      failure.value = apiErrorMessage(error, t("onboarding.failed"));
      return;
    }
    void fetchAccountShops({ force: true });
    void fetchAccountEnvironments({ force: true });
    // Saved here and not by the parent: somebody who left in the meantime no
    // longer gets the event, but can still continue from the dashboard.
    remember({ organizationId, environmentId: data.defaultEnvironmentId, name: data.name });
    emit("connected", data.defaultEnvironmentId);
  } catch {
    failure.value = t("onboarding.failed");
  } finally {
    submitting.value = false;
  }
}
</script>
