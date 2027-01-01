<template>
  <Card>
    <CardHeader>
      <CardTitle class="text-base">{{ $t("uptime.settings") }}</CardTitle>
    </CardHeader>
    <CardContent class="space-y-6">
      <!-- Interval -->
      <div class="space-y-2">
        <Label for="uptime-interval">{{ $t("uptime.interval") }}</Label>
        <div class="flex flex-wrap items-center gap-2">
          <Select v-model="interval" :disabled="savingInterval">
            <SelectTrigger id="uptime-interval" class="w-56" data-test="uptime-interval">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="default">
                {{
                  $t("uptime.intervalDefault", {
                    interval: minutes(history.defaultIntervalSeconds),
                  })
                }}
              </SelectItem>
              <SelectItem
                v-for="choice in history.intervalChoices"
                :key="choice"
                :value="String(choice)"
              >
                {{ minutes(choice) }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Button
            size="sm"
            :disabled="!intervalChanged || savingInterval"
            data-test="uptime-interval-save"
            @click="saveInterval"
          >
            {{ $t("common.save") }}
          </Button>
        </div>
        <p class="text-xs text-muted-foreground">{{ $t("uptime.intervalHint") }}</p>
      </div>

      <Separator />

      <!-- Maintenance windows -->
      <div class="space-y-3">
        <div>
          <div class="text-sm font-medium">{{ $t("uptime.maintenance") }}</div>
          <p class="text-xs text-muted-foreground">{{ $t("uptime.maintenanceHint") }}</p>
        </div>

        <ul v-if="openWindows.length" class="divide-y rounded-lg border">
          <li
            v-for="window in openWindows"
            :key="window.id"
            class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
            data-test="uptime-maintenance"
          >
            <div class="min-w-0">
              <div class="flex items-center gap-2 font-medium">
                {{ formatDateTime(window.startsAt) }} – {{ formatDateTime(window.endsAt) }}
                <Badge v-if="isRunning(window)" variant="secondary">{{
                  $t("uptime.running")
                }}</Badge>
              </div>
              <div class="text-xs text-muted-foreground">
                {{ window.reason || $t("uptime.noReason") }}
                <template v-if="window.createdByName"> · {{ window.createdByName }}</template>
              </div>
            </div>
            <Button
              variant="ghost"
              size="sm"
              :disabled="removing === window.id"
              :aria-label="$t('uptime.removeMaintenance')"
              data-test="uptime-maintenance-remove"
              @click="remove(window.id)"
            >
              {{ $t("common.delete") }}
            </Button>
          </li>
        </ul>

        <form class="grid gap-3 sm:grid-cols-[1fr_1fr_2fr_auto] sm:items-end" @submit.prevent="add">
          <div class="space-y-1">
            <Label for="uptime-maintenance-start">{{ $t("uptime.maintenanceStart") }}</Label>
            <Input
              id="uptime-maintenance-start"
              v-model="startsAt"
              type="datetime-local"
              required
              :disabled="adding"
            />
          </div>
          <div class="space-y-1">
            <Label for="uptime-maintenance-end">{{ $t("uptime.maintenanceEnd") }}</Label>
            <Input
              id="uptime-maintenance-end"
              v-model="endsAt"
              type="datetime-local"
              required
              :disabled="adding"
            />
          </div>
          <div class="space-y-1">
            <Label for="uptime-maintenance-reason">{{ $t("uptime.maintenanceReason") }}</Label>
            <Input
              id="uptime-maintenance-reason"
              v-model="reason"
              maxlength="200"
              :disabled="adding"
              :placeholder="$t('uptime.maintenanceReasonPlaceholder')"
            />
          </div>
          <Button
            type="submit"
            :disabled="adding || !startsAt || !endsAt"
            data-test="uptime-maintenance-add"
          >
            {{ $t("uptime.addMaintenance") }}
          </Button>
        </form>
        <p class="text-xs text-muted-foreground">
          {{ $t("uptime.maintenanceTimezone", { timezone }) }}
        </p>
      </div>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";

import {
  createUptimeMaintenance,
  deleteUptimeMaintenance,
  updateUptimeSettings,
  type EnvironmentUptimeHistory,
  type UptimeMaintenance,
} from "@/api/generated";
import { useAlert } from "@/composables/useAlert";
import { requireMutation } from "@/helpers/apiError";
import { formatDateTime } from "@/helpers/formatter";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useServerClock } from "@/composables/useClock";
import { maintenanceRunning } from "@/helpers/uptime";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

const props = defineProps<{
  environmentId: number;
  history: EnvironmentUptimeHistory;
  /**
   * Reloads the history of the given environment; resolves false when that
   * failed and null when the page shows another environment by now.
   */
  reload: (environmentId: number) => Promise<boolean | null>;
}>();

const { t } = useI18n();
const { success, error } = useAlert();

const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;

const storedInterval = computed(() =>
  props.history.intervalSeconds === null ? "default" : String(props.history.intervalSeconds),
);
const interval = ref(storedInterval.value);
watch(storedInterval, (value) => (interval.value = value));
const intervalChanged = computed(() => interval.value !== storedInterval.value);
const savingInterval = ref(false);

const startsAt = ref("");
const endsAt = ref("");
const reason = ref("");
const adding = ref(false);
const removing = ref<number | null>(null);

function minutes(seconds: number) {
  return t("uptime.minutes", { count: Math.round(seconds / 60) }, Math.round(seconds / 60));
}

// Windows are compared on the server's clock, which the worker uses.
const now = useServerClock(() => props.history.serverTime);

function isRunning(window: UptimeMaintenance) {
  return maintenanceRunning(window, now.value);
}

/** Windows that have not ended, so one that ends while the page is open goes away. */
const openWindows = computed(() =>
  props.history.maintenance.filter((w) => Date.parse(w.endsAt) > now.value),
);

/**
 * Success is only shown once the saved state is on screen. After navigating
 * to another environment nothing is reported: that page has its own state.
 */
async function reloaded(environmentId: number) {
  const result = await props.reload(environmentId);
  if (result === null) return false;
  if (result) return true;
  error(t("uptime.reloadFailed"));
  return false;
}

async function saveInterval() {
  const environmentId = props.environmentId;
  savingInterval.value = true;
  try {
    const result = await updateUptimeSettings({
      path: { environmentId },
      body: { intervalSeconds: interval.value === "default" ? null : Number(interval.value) },
    });
    requireMutation(result, t("uptime.saveFailed"));
    if (await reloaded(environmentId)) success(t("uptime.intervalSaved"));
  } catch (err) {
    error(err instanceof Error ? err.message : String(err));
  } finally {
    savingInterval.value = false;
  }
}

async function add() {
  const environmentId = props.environmentId;
  adding.value = true;
  try {
    const result = await createUptimeMaintenance({
      path: { environmentId },
      body: {
        // datetime-local values are in the browser's time zone.
        startsAt: new Date(startsAt.value).toISOString(),
        endsAt: new Date(endsAt.value).toISOString(),
        reason: reason.value.trim() || undefined,
      },
    });
    requireMutation(result, t("uptime.saveFailed"));
    // The window exists now. Clearing the form right away means a failed
    // reload can't lead to adding the same window twice.
    startsAt.value = "";
    endsAt.value = "";
    reason.value = "";
    if (await reloaded(environmentId)) success(t("uptime.maintenanceAdded"));
  } catch (err) {
    error(err instanceof Error ? err.message : String(err));
  } finally {
    adding.value = false;
  }
}

async function remove(id: number) {
  const environmentId = props.environmentId;
  removing.value = id;
  try {
    const result = await deleteUptimeMaintenance({
      path: { environmentId, maintenanceId: id },
    });
    requireMutation(result, t("uptime.saveFailed"));
    await reloaded(environmentId);
  } catch (err) {
    error(err instanceof Error ? err.message : String(err));
  } finally {
    removing.value = null;
  }
}
</script>
