<template>
  <div v-if="environment" class="space-y-6">
    <!-- Header -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <h1 class="min-w-0 text-2xl font-bold tracking-tight wrap-break-word">
        {{ $t("environment.editEnvironment", { name: environment.name }) }}
      </h1>
      <Button as-child variant="outline" class="w-full sm:w-auto">
        <RouterLink
          :to="{
            name: 'account.environments.detail',
            params: {
              environmentId: environment.id,
            },
          }"
        >
          {{ $t("common.cancel") }}
        </RouterLink>
      </Button>
    </div>

    <!-- Environment settings form -->
    <Card>
      <CardHeader class="px-4 pb-3 sm:px-6">
        <CardTitle class="flex items-center gap-2 text-base">
          <icon-fa6-solid:gear class="size-4 text-muted-foreground" />
          {{ $t("environment.environmentInfo") }}
        </CardTitle>
      </CardHeader>
      <CardContent class="px-4 sm:px-6">
        <form @submit="onSubmit" class="space-y-6">
          <div class="grid gap-4 sm:grid-cols-2">
            <FormField v-slot="{ componentField }" name="name">
              <FormItem>
                <FormLabel>{{ $t("common.name") }}</FormLabel>
                <FormControl>
                  <Input v-bind="componentField" autocomplete="name" />
                </FormControl>
                <FormMessage />
              </FormItem>
            </FormField>

            <FormField v-slot="{ componentField }" name="shopId">
              <FormItem>
                <FormLabel>{{ $t("environment.shop") }}</FormLabel>
                <Select v-bind="componentField">
                  <FormControl>
                    <SelectTrigger>
                      <SelectValue :placeholder="$t('environment.shop')" />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem v-for="shop in shops" :key="shop.id" :value="String(shop.id)">
                      {{ shop.organizationName + " / " + shop.name }}
                    </SelectItem>
                  </SelectContent>
                </Select>
                <FormMessage />
              </FormItem>
            </FormField>

            <FormField v-slot="{ componentField }" name="shopUrl" class="sm:col-span-2">
              <FormItem>
                <FormLabel>{{ $t("common.url") }}</FormLabel>
                <FormControl>
                  <Input v-bind="componentField" autocomplete="url" />
                </FormControl>
                <FormMessage />
              </FormItem>
            </FormField>
          </div>

          <Separator />

          <!-- Integration section -->
          <div>
            <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
              <div class="min-w-0">
                <h3 class="text-sm font-semibold">{{ $t("environment.integration") }}</h3>
                <p class="mt-0.5 text-xs text-muted-foreground">
                  <i18n-t keypath="environment.integrationDesc" tag="span" scope="global">
                    <template #pluginLink>
                      <a
                        href="https://store.shopware.com/en/frosh12599847132f/tools.html"
                        target="_blank"
                        class="text-primary hover:underline"
                        >{{ $t("environment.pluginName") }}</a
                      >
                    </template>
                  </i18n-t>
                </p>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                class="w-full whitespace-normal text-xs sm:w-auto sm:whitespace-nowrap sm:text-sm"
                @click="openPluginModal"
              >
                <icon-fa6-solid:plug class="mr-1.5 size-3" />
                {{ $t("environment.connectPlugin") }}
              </Button>
            </div>

            <div class="mt-4 grid gap-4 sm:grid-cols-2">
              <FormField v-slot="{ componentField }" name="clientId">
                <FormItem>
                  <FormLabel>{{ $t("environment.clientId") }}</FormLabel>
                  <FormControl>
                    <Input v-bind="componentField" />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              </FormField>

              <FormField v-slot="{ componentField }" name="clientSecret">
                <FormItem>
                  <FormLabel>{{ $t("environment.clientSecret") }}</FormLabel>
                  <FormControl>
                    <Input v-bind="componentField" />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              </FormField>
            </div>
          </div>

          <Separator />

          <!-- Health check thresholds -->
          <div>
            <h3 class="text-sm font-semibold">{{ $t("environment.healthChecks") }}</h3>
            <p class="mt-0.5 text-xs text-muted-foreground">
              {{ $t("environment.taskGraceDesc") }}
            </p>

            <div class="mt-4 grid gap-4 sm:grid-cols-2">
              <FormField v-slot="{ componentField }" name="taskGraceMinutes">
                <FormItem>
                  <FormLabel>{{ $t("environment.taskGrace") }}</FormLabel>
                  <FormControl>
                    <Input v-bind="componentField" type="number" min="0" step="1" />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              </FormField>
            </div>
          </div>

          <div class="flex justify-end">
            <Button :disabled="isSubmitting" type="submit">
              <icon-fa6-solid:floppy-disk
                v-if="!isSubmitting"
                class="mr-1.5 size-3.5"
                aria-hidden="true"
              />
              <icon-line-md:loading-twotone-loop v-else class="mr-1.5 size-3.5" />
              {{ $t("common.save") }}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>

    <!-- Sitespeed settings -->
    <Card v-if="instanceConfig?.sitespeedEnabled !== false">
      <CardHeader class="px-4 pb-3 sm:px-6">
        <CardTitle class="flex items-center gap-2 text-base">
          <icon-fa6-solid:rocket class="size-4 text-muted-foreground" />
          {{ $t("environment.sitespeed") }}
        </CardTitle>
      </CardHeader>
      <CardContent class="px-4 sm:px-6">
        <p class="mb-4 text-sm text-muted-foreground">{{ $t("environment.sitespeedDesc") }}</p>

        <form @submit.prevent="onSitespeedSubmit" class="space-y-4">
          <label class="flex cursor-pointer items-center gap-3">
            <Switch v-model="sitespeedEnabled" />
            <span class="text-sm font-medium">{{ $t("environment.sitespeedEnabled") }}</span>
          </label>

          <div v-if="sitespeedEnabled" class="space-y-3 rounded-lg border bg-muted/30 p-4">
            <label class="text-sm font-medium">{{ $t("environment.sitespeedUrls") }}</label>

            <div v-for="(url, index) in sitespeedUrls" :key="index" class="flex items-center gap-2">
              <Input
                :model-value="sitespeedUrls[index]"
                type="url"
                placeholder="example.com"
                class="flex-1"
                @update:model-value="sitespeedUrls[index] = $event as string"
              />
              <Button
                type="button"
                variant="ghost"
                size="icon"
                class="size-8 shrink-0 text-muted-foreground hover:text-destructive"
                @click="removeSitespeedUrl(index)"
              >
                <icon-fa6-solid:xmark class="size-3.5" />
              </Button>
            </div>

            <Button
              v-if="sitespeedUrls.length < 5"
              type="button"
              variant="outline"
              size="sm"
              @click="addSitespeedUrl"
            >
              <icon-fa6-solid:plus class="mr-1.5 size-3" />
              {{ $t("environment.newUrl") }}
            </Button>

            <p class="text-xs text-muted-foreground">
              {{ $t("environment.sitespeedScheduleDesc") }}
            </p>
          </div>

          <div class="flex justify-end">
            <Button
              :disabled="isSitespeedSubmitting || !isSitespeedFormValid"
              type="submit"
              class="w-full whitespace-normal text-xs sm:w-auto sm:whitespace-nowrap sm:text-sm"
            >
              <icon-fa6-solid:floppy-disk
                v-if="!isSitespeedSubmitting"
                class="mr-1.5 size-3.5"
                aria-hidden="true"
              />
              <icon-line-md:loading-twotone-loop v-else class="mr-1.5 size-3.5" />
              {{ $t("environment.saveSitespeedSettings") }}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>

    <!-- Account monitoring -->
    <Card>
      <CardHeader class="px-4 pb-3 sm:px-6">
        <CardTitle class="flex items-center gap-2 text-base">
          <icon-fa6-solid:user-shield class="size-4 text-muted-foreground" />
          {{ $t("environment.accountMonitoring") }}
        </CardTitle>
      </CardHeader>
      <CardContent class="px-4 sm:px-6">
        <p class="mb-4 text-sm text-muted-foreground">
          {{ $t("environment.accountMonitoringDesc") }}
        </p>

        <form @submit.prevent="onAccountMonitoringSubmit" class="space-y-4">
          <label class="flex cursor-pointer items-center gap-3">
            <Switch v-model="accountMonitoringEnabled" />
            <span class="text-sm font-medium">
              {{ $t("environment.accountMonitoringEnabled") }}
            </span>
          </label>

          <div class="space-y-2 rounded-lg border bg-muted/30 p-4 text-xs text-muted-foreground">
            <p>{{ $t("environment.accountMonitoringHint") }}</p>
            <p>{{ $t("environment.accountMonitoringRequires") }}</p>
          </div>

          <div class="flex justify-end">
            <Button
              :disabled="isAccountMonitoringSubmitting"
              type="submit"
              class="w-full whitespace-normal text-xs sm:w-auto sm:whitespace-nowrap sm:text-sm"
            >
              <icon-fa6-solid:floppy-disk
                v-if="!isAccountMonitoringSubmitting"
                class="mr-1.5 size-3.5"
                aria-hidden="true"
              />
              <icon-line-md:loading-twotone-loop v-else class="mr-1.5 size-3.5" />
              {{ $t("common.save") }}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>

    <!-- Danger zone -->
    <Card v-if="canManage" class="border-destructive/30">
      <CardHeader class="px-4 pb-3 sm:px-6">
        <CardTitle class="flex items-center gap-2 text-base text-destructive">
          <icon-fa6-solid:triangle-exclamation class="size-4" />
          {{ $t("environment.deleteEnvironmentTitle", { name: environment.name }) }}
        </CardTitle>
      </CardHeader>
      <CardContent class="px-4 sm:px-6">
        <p class="mb-4 text-sm text-muted-foreground">
          {{ $t("environment.deleteEnvironmentWarning") }}
        </p>
        <Button type="button" variant="destructive" @click="showEnvironmentDeletionModal = true">
          <icon-fa6-solid:trash class="mr-1.5 size-3.5" />
          {{ $t("environment.deleteEnvironment") }}
        </Button>
      </CardContent>
    </Card>

    <!-- Modals -->
    <DeleteConfirmationModal
      :show="showEnvironmentDeletionModal"
      :title="$t('environment.deleteEnvironment')"
      :entity-name="environment?.name || $t('environment.thisEnvironment')"
      @close="showEnvironmentDeletionModal = false"
      @confirm="deleteEnvironment"
    />

    <PluginConnectionModal
      v-model:base64="pluginBase64"
      :show="showPluginModal"
      :error="pluginError"
      @close="closePluginModal"
      @import="processPluginData"
    />
  </div>
</template>

<script setup lang="ts">
import { apiErrorMessage } from "@/helpers/apiError";
import { useAlert } from "@/composables/useAlert";
import { useInstanceConfig } from "@/composables/useInstanceConfig";
import { fetchAccountEnvironments } from "@/composables/useAccountEnvironments";
import { fetchAccountShops } from "@/composables/useAccountShops";
import {
  deleteEnvironment as apiDeleteEnvironment,
  getAccountShops,
  getEnvironment,
  type AccountShop,
  type EnvironmentDetail,
  updateEnvironment,
  updateAccountMonitoringSettings,
  updateSitespeedSettings,
} from "@/api/generated";
import { useForm } from "vee-validate";
import { ref, computed } from "vue";
import { useI18n } from "vue-i18n";
import { RouterLink, useRoute, useRouter } from "vue-router";
import { toTypedSchema } from "@/helpers/toTypedSchema";
import * as z from "zod/mini";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { Switch } from "@/components/ui/switch";
import { FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/components/ui/form";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import DeleteConfirmationModal from "@/components/modal/DeleteConfirmationModal.vue";
import { useCanManageOrganization } from "@/composables/useCanManageOrganization";
import PluginConnectionModal from "@/components/modal/PluginConnectionModal.vue";
import { parsePluginData } from "@/helpers/pluginData";

const { t } = useI18n();
const { error, success } = useAlert();
const { config: instanceConfig } = useInstanceConfig();
const router = useRouter();
const route = useRoute();
const environment = ref<EnvironmentDetail | null>(null);
const canManage = useCanManageOrganization(() => environment.value?.organizationId);
const isLoading = ref(false);
const shops = ref<AccountShop[]>([]);
const selectedShopId = ref<number>(0);

const environmentId = Number.parseInt(route.params.environmentId as string, 10);

// Mirrors the database default, so an environment saved before the field existed
// still shows the value the checks actually use.
const DEFAULT_TASK_GRACE_MINUTES = 10;

getAccountShops().then(({ data }) => {
  if (data) shops.value = data;
});

/**
 * Loads the environment into the form.
 *
 * Returns whether it succeeded. useAlert holds a single alert, so a caller that
 * announces success right after a failed reload would wipe the explanation off
 * the screen -- and the reader would be told a save worked while looking at a
 * form that no longer reflects the server.
 */
async function loadEnvironment(): Promise<boolean> {
  isLoading.value = true;
  const {
    data,
    error: apiError,
    response,
  } = await getEnvironment({
    path: { environmentId },
  });
  if (!data) {
    // Say so rather than failing quietly: after a saved setting the success
    // message is on screen, and without this the reader would go on editing a
    // form that no longer reflects the server.
    error(apiErrorMessage(apiError, t("environment.reloadFailed")));

    // Gone or no longer permitted is final, so let the editor close. Anything
    // else keeps whatever was loaded before -- the form is deliberately NOT
    // repopulated from that stale object, because after a saved setting it
    // would snap the control back to the value that was just replaced and
    // saving again would submit the opposite of what the screen shows.
    if (response?.status === 404 || response?.status === 403) {
      environment.value = null;
    }
    isLoading.value = false;
    return false;
  }
  environment.value = data;

  if (data.organizationId) {
    const { data: shopsData } = await getAccountShops();
    if (shopsData) shops.value = shopsData;
    selectedShopId.value = data.shopId ?? 0;
  }

  sitespeedEnabled.value = data.sitespeedEnabled ?? false;
  accountMonitoringEnabled.value = data.accountMonitoringEnabled ?? true;
  sitespeedUrls.value = data.sitespeedUrls ? [...data.sitespeedUrls] : [];

  setFieldValue("name", data.name);
  setFieldValue("shopUrl", data.url);
  setFieldValue("shopId", String(data.shopId ?? ""));
  setFieldValue("taskGraceMinutes", data.taskGraceMinutes ?? DEFAULT_TASK_GRACE_MINUTES);

  isLoading.value = false;
  return true;
}

loadEnvironment();

const showEnvironmentDeletionModal = ref(false);
const sitespeedUrls = ref<string[]>([]);
const sitespeedEnabled = ref(false);
const accountMonitoringEnabled = ref(false);
const isAccountMonitoringSubmitting = ref(false);
const isSitespeedSubmitting = ref(false);

const showPluginModal = ref(false);
const pluginBase64 = ref("");
const pluginError = ref("");

const isSitespeedFormValid = computed(() => {
  if (!sitespeedEnabled.value) return true;
  return sitespeedUrls.value.some((url) => url.trim() !== "");
});

const schema = toTypedSchema(
  z
    .object({
      name: z
        .string({ error: t("validation.environmentNameRequired") })
        .check(z.minLength(1, t("validation.environmentNameRequired"))),
      shopUrl: z
        .string({ error: t("validation.environmentUrlRequired") })
        .check(
          z.minLength(1, t("validation.environmentUrlRequired")),
          z.url(t("validation.environmentUrlInvalid")),
        ),
      shopId: z
        .string({ error: t("validation.shopRequired") })
        .check(z.minLength(1, t("validation.shopRequired"))),
      clientId: z.optional(z.string()),
      clientSecret: z.optional(z.string()),
      taskGraceMinutes: z.coerce
        .number({ error: t("validation.taskGraceRange") })
        .check(z.int(t("validation.taskGraceRange")), z.minimum(0, t("validation.taskGraceRange"))),
    })
    .check(
      // The stored secret is never sent to a new URL or client ID, so changing
      // either needs the secret again.
      z.superRefine((values, ctx) => {
        const storedUrl = environment.value?.url.replace(/\/+$/, "");
        const urlChanged =
          storedUrl !== undefined && values.shopUrl.replace(/\/+$/, "") !== storedUrl;
        if ((urlChanged || values.clientId) && !values.clientSecret) {
          ctx.addIssue({
            code: "custom",
            path: ["clientSecret"],
            message: t("validation.clientSecretRequiredForTarget"),
          });
        }
      }),
    ),
);

const { handleSubmit, isSubmitting, setFieldValue } = useForm({
  validationSchema: schema,
});

const onSubmit = handleSubmit(async (values) => {
  if (environment.value) {
    try {
      let shopUrl = values.shopUrl;
      if (shopUrl) {
        shopUrl = shopUrl.replace(/\/+$/, "");
      }
      const { error: apiError } = await updateEnvironment({
        path: { environmentId: environment.value.id },
        body: {
          name: values.name,
          shopUrl,
          clientId: values.clientId || undefined,
          clientSecret: values.clientSecret || undefined,
          shopId: Number(values.shopId),
          taskGraceMinutes: values.taskGraceMinutes,
        },
      });

      if (apiError) {
        error(
          apiErrorMessage(apiError, "Request failed. Please check the settings and try again."),
        );
        return;
      }

      await Promise.all([fetchAccountShops(), fetchAccountEnvironments()]);

      router.push({
        name: "account.environments.detail",
        params: {
          environmentId: environment.value.id,
        },
      });
    } catch (e) {
      error(e instanceof Error ? e.message : String(e));
    }
  }
});

async function deleteEnvironment() {
  if (environment.value) {
    try {
      const { error: apiError } = await apiDeleteEnvironment({
        path: { environmentId: environment.value.id },
      });
      if (apiError) {
        error(
          apiErrorMessage(apiError, "Request failed. Please check the settings and try again."),
        );
        return;
      }
      await Promise.all([fetchAccountShops(), fetchAccountEnvironments()]);
      router.push({ name: "account.shop.list" });
    } catch (err) {
      error(err instanceof Error ? err.message : String(err));
    }
  }
}

function addSitespeedUrl() {
  sitespeedUrls.value.push("");
}

function removeSitespeedUrl(index: number) {
  sitespeedUrls.value.splice(index, 1);
}

async function onAccountMonitoringSubmit() {
  if (!environment.value) return;
  try {
    isAccountMonitoringSubmitting.value = true;

    const { error: apiError } = await updateAccountMonitoringSettings({
      path: { environmentId: environment.value.id },
      body: { enabled: accountMonitoringEnabled.value },
    });

    if (apiError) {
      error(apiErrorMessage(apiError, "Request failed. Please check the settings and try again."));
      return;
    }

    if (await loadEnvironment()) {
      success(t("environment.accountMonitoringSaved"));
    }
  } catch (e) {
    error(e instanceof Error ? e.message : String(e));
  } finally {
    isAccountMonitoringSubmitting.value = false;
  }
}

async function onSitespeedSubmit() {
  if (environment.value) {
    try {
      isSitespeedSubmitting.value = true;

      const urls = sitespeedUrls.value.map((url) => url.trim()).filter(Boolean);
      if (sitespeedEnabled.value && urls.length === 0) {
        error(t("environment.sitespeedUrlRequired"));
        return;
      }

      const { error: apiError } = await updateSitespeedSettings({
        path: { environmentId: environment.value.id },
        body: {
          enabled: sitespeedEnabled.value,
          urls,
        },
      });

      if (apiError) {
        error(
          apiErrorMessage(apiError, "Request failed. Please check the settings and try again."),
        );
        return;
      }

      if (await loadEnvironment()) {
        success(t("environment.sitespeedSaved"));
      }
    } catch (e) {
      error(e instanceof Error ? e.message : String(e));
    } finally {
      isSitespeedSubmitting.value = false;
    }
  }
}

function openPluginModal() {
  showPluginModal.value = true;
  pluginBase64.value = "";
  pluginError.value = "";
}

const closePluginModal = () => {
  showPluginModal.value = false;
  pluginBase64.value = "";
  pluginError.value = "";
};

function processPluginData() {
  pluginError.value = "";
  try {
    const data = parsePluginData(pluginBase64.value);
    setFieldValue("shopUrl", data.url);
    setFieldValue("clientId", data.clientId);
    setFieldValue("clientSecret", data.clientSecret);
    closePluginModal();
  } catch (err: unknown) {
    const message = err instanceof Error ? err.message : "";
    if (message === "EMPTY_INPUT") {
      pluginError.value = t("environment.base64Error");
    } else if (message === "INVALID_DATA") {
      pluginError.value = t("environment.base64InvalidData");
    } else {
      pluginError.value = t("environment.base64InvalidFormat");
    }
  }
}
</script>
