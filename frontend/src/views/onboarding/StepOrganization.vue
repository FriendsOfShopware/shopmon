<template>
  <StepLayout
    :title="$t('onboarding.organization.title')"
    :intro="$t('onboarding.organization.intro')"
    :aside-title="$t('onboarding.organization.asideTitle')"
  >
    <form class="space-y-4" @submit.prevent="submit">
      <div class="space-y-2">
        <Label for="organization-name">{{ $t("onboarding.organization.name") }}</Label>
        <Input
          id="organization-name"
          v-model="name"
          :placeholder="$t('onboarding.organization.placeholder')"
          autocomplete="organization"
          required
        />
      </div>
      <Alert v-if="failure" variant="destructive">
        <AlertDescription>{{ failure }}</AlertDescription>
      </Alert>
      <Button type="submit" :disabled="submitting || !name.trim()">
        <icon-line-md:loading-twotone-loop v-if="submitting" class="size-3.5" />
        {{ $t("onboarding.organization.submit") }}
      </Button>
    </form>

    <p class="border-t pt-4 text-sm text-muted-foreground">
      <span class="font-medium text-foreground">{{ $t("onboarding.organization.joinTitle") }}</span>
      {{ $t("onboarding.organization.joinText") }}
    </p>

    <template #aside>
      <!-- The one idea everything else builds on, as a picture. -->
      <div class="space-y-2 rounded-lg border bg-card p-3 text-foreground">
        <div class="flex items-center gap-2 font-medium">
          <icon-fa6-solid:building class="size-3.5 text-primary" />
          {{ name.trim() || $t("onboarding.organization.placeholder") }}
        </div>
        <div class="ml-1.5 space-y-2 border-l-2 pl-4">
          <div class="flex items-center gap-2">
            <icon-fa6-solid:folder class="size-3.5 text-primary" />
            {{ $t("onboarding.organization.exampleShop") }}
          </div>
          <div class="ml-1.5 space-y-1.5 border-l-2 pl-4 text-muted-foreground">
            <div>{{ $t("environment.exampleProduction") }}</div>
            <div>{{ $t("environment.exampleStaging") }}</div>
          </div>
        </div>
      </div>
      <p>{{ $t("onboarding.organization.asideOrganization") }}</p>
      <p>{{ $t("onboarding.organization.asideShop") }}</p>
      <p>{{ $t("onboarding.organization.asideEnvironment") }}</p>
    </template>
  </StepLayout>
</template>

<script setup lang="ts">
import { ref } from "vue";
import { useI18n } from "vue-i18n";
import { createOrganization } from "@/api/generated";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { fetchSession } from "@/composables/useSession";
import { apiErrorMessage } from "@/helpers/apiError";
import StepLayout from "./StepLayout.vue";

const { t } = useI18n();
const name = ref("");
const failure = ref("");
const submitting = ref(false);

async function submit() {
  submitting.value = true;
  failure.value = "";
  try {
    const { error } = await createOrganization({ body: { name: name.value.trim() } });
    if (error) {
      failure.value = apiErrorMessage(error, t("onboarding.failed"));
      return;
    }
    // The new organization becomes the active one, which opens the next step.
    await fetchSession();
  } catch {
    failure.value = t("onboarding.failed");
  } finally {
    submitting.value = false;
  }
}
</script>
