<template>
  <div class="space-y-6">
    <div v-if="loading && !history" class="py-16 text-center text-sm text-muted-foreground">
      {{ $t("common.loading") }}
    </div>

    <Alert v-else-if="loadFailed" variant="destructive" data-test="uptime-load-failed">
      <CircleX class="size-4" />
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {{ $t("uptime.loadFailed") }}
        <Button size="sm" variant="outline" @click="load">{{ $t("common.retry") }}</Button>
      </AlertDescription>
    </Alert>

    <template v-else-if="history">
      <Alert v-if="!history.enabled" data-test="uptime-paused">
        <AlertDescription>{{ $t("uptime.pausedHint") }}</AlertDescription>
      </Alert>

      <!-- Headline numbers -->
      <div class="grid grid-cols-2 gap-3 md:grid-cols-4">
        <div class="rounded-xl border px-4 py-3">
          <div class="text-xs text-muted-foreground">
            {{ $t("uptime.current") }}
          </div>
          <div class="mt-1 flex items-center gap-2 text-sm font-medium" data-test="uptime-current">
            <StatusIcon :status="currentStatusIcon" />
            {{ currentStatusText }}
          </div>
          <div
            v-if="inMaintenance"
            class="mt-1 text-xs text-info"
            data-test="uptime-in-maintenance"
          >
            {{ $t("uptime.inMaintenance") }}
          </div>
        </div>
        <div class="rounded-xl border px-4 py-3">
          <div class="text-xs text-muted-foreground">
            {{ $t("uptime.availability30d") }}
          </div>
          <div class="mt-1 text-lg font-semibold tabular-nums" data-test="uptime-30d">
            {{ formatAvailability(history.availability30d) }}
          </div>
        </div>
        <div class="rounded-xl border px-4 py-3">
          <div class="text-xs text-muted-foreground">
            {{ $t("uptime.availability90d") }}
          </div>
          <div class="mt-1 text-lg font-semibold tabular-nums" data-test="uptime-90d">
            {{ formatAvailability(history.availability90d) }}
          </div>
        </div>
        <div class="rounded-xl border px-4 py-3">
          <div class="text-xs text-muted-foreground">
            {{ $t("uptime.incidents90d") }}
          </div>
          <div class="mt-1 text-lg font-semibold tabular-nums" data-test="uptime-incident-count">
            {{ history.incidentCount }}
          </div>
        </div>
      </div>

      <!-- 90-day bar -->
      <Card>
        <CardHeader>
          <CardTitle class="text-base">{{ $t("uptime.last90Days") }}</CardTitle>
        </CardHeader>
        <CardContent>
          <div class="relative" @mouseleave="hoveredDay = null">
            <div
              class="flex h-10 items-stretch gap-0.5"
              role="img"
              :aria-label="
                $t('uptime.barLabel', {
                  availability: formatAvailability(history.availability90d),
                  incidents: history.incidentCount,
                })
              "
            >
              <div
                v-for="(day, index) in history.days"
                :key="day.date"
                data-test="uptime-day"
                :data-tone="uptimeDayTone(day.availability)"
                :class="[
                  'min-w-0 flex-1 rounded-[2px] transition-opacity',
                  toneClass[uptimeDayTone(day.availability)],
                  hoveredDay !== null && hoveredDay !== index ? 'opacity-60' : '',
                ]"
                @mouseenter="hoveredDay = index"
              />
            </div>
            <div
              v-if="hoveredDayEntry"
              class="pointer-events-none absolute bottom-full z-10 mb-2 w-max max-w-56 -translate-x-1/2 rounded-md border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md"
              :style="{
                left: `${((hoveredDay! + 0.5) / history.days.length) * 100}%`,
              }"
              role="tooltip"
            >
              <div class="font-medium">
                {{ formatUtcDay(hoveredDayEntry.date) }}
              </div>
              <div v-if="hoveredDayEntry.availability === null" class="text-muted-foreground">
                {{ $t("uptime.noData") }}
              </div>
              <template v-else>
                <div>
                  {{ formatAvailability(hoveredDayEntry.availability) }}
                </div>
                <div v-if="hoveredDayEntry.downtimeSeconds" class="text-muted-foreground">
                  {{
                    $t("uptime.downFor", {
                      duration: formatUptimeDuration(hoveredDayEntry.downtimeSeconds),
                    })
                  }}
                </div>
              </template>
            </div>
          </div>
          <div class="mt-2 flex justify-between text-xs text-muted-foreground">
            <span>{{ $t("uptime.daysAgo", { count: history.days.length - 1 }) }}</span>
            <span>{{ $t("uptime.today") }}</span>
          </div>
          <ul class="mt-4 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
            <li v-for="tone in legend" :key="tone" class="flex items-center gap-1.5">
              <span :class="['size-2.5 rounded-[2px]', toneClass[tone]]" />
              {{ $t(`uptime.tone.${tone}`) }}
            </li>
          </ul>
          <p class="mt-3 text-xs text-muted-foreground">
            {{ $t("uptime.utcHint") }}
          </p>
        </CardContent>
      </Card>

      <!-- Latency of the last 24 hours -->
      <Card>
        <CardHeader>
          <CardTitle class="text-base">{{ $t("uptime.latency24h") }}</CardTitle>
        </CardHeader>
        <CardContent>
          <div v-if="!hasLatency" class="py-6 text-center text-sm text-muted-foreground">
            {{ $t("uptime.noLatency") }}
          </div>
          <div v-else class="flex gap-3">
            <div
              class="flex h-32 w-14 shrink-0 flex-col justify-between text-right text-xs tabular-nums text-muted-foreground"
            >
              <span>{{ latencyScale }} ms</span>
              <span>0</span>
            </div>
            <div class="min-w-0 flex-1">
              <div class="relative" @mouseleave="hoveredHour = null">
                <div
                  class="flex h-32 items-end gap-0.5 border-b"
                  role="img"
                  :aria-label="$t('uptime.latencyLabel', { average: averageLatency })"
                >
                  <div
                    v-for="(hour, index) in history.hours"
                    :key="hour.hour"
                    class="flex h-full min-w-0 flex-1 items-end"
                    @mouseenter="hoveredHour = index"
                  >
                    <div
                      v-if="hour.avgLatencyMs !== null"
                      data-test="uptime-latency-bar"
                      :class="[
                        'w-full rounded-t-[4px] transition-opacity',
                        hour.failed ? 'bg-warning' : 'bg-primary/70',
                        hoveredHour !== null && hoveredHour !== index ? 'opacity-50' : '',
                      ]"
                      :style="{
                        height: `${Math.max(2, (hour.avgLatencyMs / latencyScale) * 100)}%`,
                      }"
                    />
                  </div>
                </div>
                <div
                  v-if="hoveredHourEntry"
                  class="pointer-events-none absolute bottom-full z-10 mb-2 w-max -translate-x-1/2 rounded-md border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md"
                  :style="{
                    left: `${((hoveredHour! + 0.5) / history.hours.length) * 100}%`,
                  }"
                  role="tooltip"
                >
                  <div class="font-medium">
                    {{ formatHour(hoveredHourEntry.hour) }}
                  </div>
                  <template v-if="hoveredHourEntry.avgLatencyMs !== null">
                    <div>
                      {{
                        $t("uptime.avgLatency", {
                          ms: hoveredHourEntry.avgLatencyMs,
                        })
                      }}
                    </div>
                    <div class="text-muted-foreground">
                      {{
                        $t("uptime.maxLatency", {
                          ms: hoveredHourEntry.maxLatencyMs,
                        })
                      }}
                    </div>
                  </template>
                  <div v-else class="text-muted-foreground">
                    {{ $t("uptime.noAnswer") }}
                  </div>
                  <div v-if="hoveredHourEntry.failed" class="text-warning">
                    {{
                      $t("uptime.failedChecks", {
                        count: hoveredHourEntry.failed,
                      })
                    }}
                  </div>
                </div>
              </div>
              <div class="mt-2 flex justify-between text-xs text-muted-foreground">
                <span>{{ formatHour(history.hours[0]?.hour) }}</span>
                <span>{{ $t("uptime.now") }}</span>
              </div>
              <ul class="mt-4 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
                <li class="flex items-center gap-1.5">
                  <span class="size-2.5 rounded-[2px] bg-primary/70" />
                  {{ $t("uptime.avgLatencyLegend") }}
                </li>
                <li class="flex items-center gap-1.5">
                  <span class="size-2.5 rounded-[2px] bg-warning" />
                  {{ $t("uptime.failedHourLegend") }}
                </li>
              </ul>
            </div>
          </div>
        </CardContent>
      </Card>

      <!-- Incidents -->
      <Card>
        <CardHeader>
          <CardTitle class="text-base">{{ $t("uptime.incidents") }}</CardTitle>
        </CardHeader>
        <CardContent>
          <div
            v-if="!history.incidents.length"
            class="py-6 text-center text-sm text-muted-foreground"
          >
            {{ $t("uptime.noIncidents") }}
          </div>
          <div v-else class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead>
                <tr class="border-b text-left text-xs text-muted-foreground">
                  <th class="py-2 pr-4 font-medium">
                    {{ $t("uptime.started") }}
                  </th>
                  <th class="py-2 pr-4 font-medium">
                    {{ $t("uptime.duration") }}
                  </th>
                  <th class="py-2 font-medium">{{ $t("uptime.reason") }}</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="incident in history.incidents"
                  :key="incident.id"
                  class="border-b last:border-0"
                  data-test="uptime-incident"
                >
                  <td class="py-2 pr-4 whitespace-nowrap">
                    {{ formatDateTime(incident.startedAt) }}
                  </td>
                  <td class="py-2 pr-4 whitespace-nowrap tabular-nums">
                    <span v-if="incident.resolvedAt">{{
                      formatUptimeDuration(incident.durationSeconds)
                    }}</span>
                    <span v-else class="font-medium text-destructive">{{
                      $t("uptime.ongoing", {
                        duration: formatUptimeDuration(incident.durationSeconds),
                      })
                    }}</span>
                  </td>
                  <td class="py-2 text-muted-foreground">
                    {{ incidentReason(incident) }}
                  </td>
                </tr>
              </tbody>
            </table>
            <p
              v-if="history.incidentCount > history.incidents.length"
              class="mt-3 text-xs text-muted-foreground"
              data-test="uptime-incidents-shown"
            >
              {{
                $t("uptime.incidentsShown", {
                  shown: history.incidents.length,
                  total: history.incidentCount,
                })
              }}
            </p>
          </div>
        </CardContent>
      </Card>
      <UptimeSettings
        v-if="loadedId !== null"
        :key="loadedId"
        :environment-id="loadedId"
        :history="history"
        :reload="refresh"
      />
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute } from "vue-router";
import { useI18n } from "vue-i18n";

import {
  getEnvironmentUptimeHistory,
  type EnvironmentUptimeHistory,
  type UptimeIncident,
} from "@/api/generated";
import { useAlert } from "@/composables/useAlert";
import { useEnvironmentDetail } from "@/composables/useEnvironmentDetail";
import { formatDateTime } from "@/helpers/formatter";
import {
  formatAvailability,
  formatUptimeDuration,
  uptimeDayTone,
  formatUtcDay,
  maintenanceRunning,
  uptimeSummary,
  type UptimeTone,
} from "@/helpers/uptime";

import StatusIcon from "@/components/StatusIcon.vue";
import UptimeSettings from "@/components/environment/UptimeSettings.vue";
import { useServerClock } from "@/composables/useClock";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { CircleX } from "lucide-vue-next";

const route = useRoute();
const { t } = useI18n();
const { error } = useAlert();
const { environment } = useEnvironmentDetail();

const history = ref<EnvironmentUptimeHistory | null>(null);
const loading = ref(true);
const loadFailed = ref(false);
const hoveredDay = ref<number | null>(null);
const hoveredHour = ref<number | null>(null);

const toneClass: Record<UptimeTone, string> = {
  up: "bg-success",
  minor: "bg-warning",
  major: "bg-destructive",
  none: "bg-muted",
};
const legend: UptimeTone[] = ["up", "minor", "major", "none"];

const currentStatusText = computed(() =>
  history.value && !history.value.enabled
    ? t("uptime.paused")
    : uptimeSummary(environment.value?.uptime, t),
);
const currentStatusIcon = computed(() => {
  const status = environment.value?.uptime?.status;
  if (environment.value?.uptime?.blocked && status !== "down") return "yellow";
  if (status === "up") return "green";
  if (status === "down") return "red";
  return "info";
});

const hoveredDayEntry = computed(() =>
  hoveredDay.value === null ? null : (history.value?.days[hoveredDay.value] ?? null),
);
const hoveredHourEntry = computed(() =>
  hoveredHour.value === null ? null : (history.value?.hours[hoveredHour.value] ?? null),
);

const latencies = computed(() =>
  (history.value?.hours ?? [])
    .map((hour) => hour.avgLatencyMs)
    .filter((ms): ms is number => ms !== null),
);
const hasLatency = computed(() => latencies.value.length > 0);
const averageLatency = computed(() =>
  latencies.value.length
    ? Math.round(latencies.value.reduce((sum, ms) => sum + ms, 0) / latencies.value.length)
    : 0,
);
/** The top of the latency axis: the slowest hour, rounded up to a readable step. */
const latencyScale = computed(() => {
  const peak = Math.max(1, ...latencies.value);
  const step = peak <= 200 ? 50 : peak <= 1000 ? 100 : 500;
  return Math.ceil(peak / step) * step;
});

function formatHour(value: string | undefined) {
  if (!value) return "";
  return new Date(value).toLocaleTimeString(undefined, {
    hour: "2-digit",
    minute: "2-digit",
  });
}

function incidentReason(incident: UptimeIncident) {
  return incident.error ?? (incident.statusCode ? `HTTP ${incident.statusCode}` : "–");
}

// The clock moves on while the page stays open, so a window that starts or
// ends is shown without a reload.
const now = useServerClock(() => history.value?.serverTime);
const inMaintenance = computed(() =>
  (history.value?.maintenance ?? []).some((w) => maintenanceRunning(w, now.value)),
);

/** The environment the shown history belongs to. */
const loadedId = ref<number | null>(null);
let requestId = 0;

/**
 * Loads the history of the environment in the route. On a refresh of the same
 * environment the old history stays visible when the request fails; another
 * environment never shows the previous one's history or settings.
 */
async function load(): Promise<boolean> {
  const raw = route.params.environmentId;
  if (!raw) return false;
  const id = Number(raw);
  const refreshing = loadedId.value === id && history.value !== null;
  if (!refreshing) {
    history.value = null;
    loadedId.value = null;
  }
  const request = ++requestId;
  loading.value = true;
  loadFailed.value = false;
  try {
    // The client resolves with an error instead of throwing, so a failed
    // request must not be rendered as an empty history.
    const { data, error: responseError } = await getEnvironmentUptimeHistory({
      path: { environmentId: id },
    });
    if (request !== requestId) return false;
    if (responseError || !data) {
      if (!refreshing) loadFailed.value = true;
      return false;
    }
    history.value = data;
    loadedId.value = id;
    return true;
  } catch (err) {
    if (request !== requestId) return false;
    if (!refreshing) loadFailed.value = true;
    error(err instanceof Error ? err.message : String(err));
    return false;
  } finally {
    if (request === requestId) loading.value = false;
  }
}

/**
 * Reloads after a change to environmentId. A change that finishes after the
 * user moved to another environment leaves that page alone (null).
 */
function refresh(environmentId: number): Promise<boolean | null> {
  if (Number(route.params.environmentId) !== environmentId) return Promise.resolve(null);
  return load();
}

watch(() => route.params.environmentId, load, { immediate: true });
</script>
