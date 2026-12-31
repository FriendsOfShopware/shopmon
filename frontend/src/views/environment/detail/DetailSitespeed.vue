<template>
  <!-- Not enabled -->
  <Alert v-if="environment && !environment.sitespeedEnabled" variant="default">
    <AlertDescription>{{ $t("environment.sitespeedActivateDesc") }}</AlertDescription>
  </Alert>

  <div v-else-if="environment && environment.sitespeedEnabled" class="space-y-6">
    <!-- Latest metrics summary -->
    <div v-if="latest" class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-4">
      <Card v-for="metric in metricCards" :key="metric.label">
        <CardContent class="p-4">
          <div class="text-xs font-medium text-muted-foreground">{{ metric.label }}</div>
          <div class="mt-1 text-xl font-bold tabular-nums" :class="metric.color">
            {{ metric.value }}
          </div>
          <div v-if="metric.delta" class="mt-0.5 text-xs tabular-nums" :class="metric.deltaColor">
            {{ metric.delta }}
          </div>
        </CardContent>
      </Card>
    </div>

    <!-- Timespan filter + external link -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-semibold">{{ $t("shopDetail.performanceOverTime") }}</h2>
      <div class="flex items-center gap-2">
        <label class="flex cursor-pointer items-center gap-2 text-sm text-muted-foreground">
          <Switch v-model="showTrend" />
          {{ $t("sitespeed.medianTrend") }}
        </label>
        <Select v-model="timespan">
          <SelectTrigger class="w-44" :aria-label="$t('sitespeed.timespan')">
            <SelectValue :placeholder="$t('sitespeed.timespan')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="option in timespanOptions" :key="option.value" :value="option.value">
              {{ option.label }}
            </SelectItem>
          </SelectContent>
        </Select>
        <Button
          v-if="latest && environment.sitespeedDetailUrl"
          variant="outline"
          size="sm"
          as-child
        >
          <a :href="environment.sitespeedDetailUrl" target="_blank">
            <icon-fa6-solid:chart-line class="mr-1.5 size-3" />
            {{ $t("sitespeed.sitespeedDetails", { name: $t("nav.sitespeed") }) }}
            <icon-fa6-solid:arrow-up-right-from-square class="ml-1.5 size-2.5" />
          </a>
        </Button>
      </div>
    </div>

    <!-- Charts -->
    <template v-if="showSitespeedData && visibleSitespeeds.length">
      <Card>
        <CardHeader class="pb-2">
          <CardTitle class="text-base">{{ $t("sitespeed.performanceOverTime") }}</CardTitle>
        </CardHeader>
        <CardContent>
          <div class="h-72">
            <canvas ref="timeChartCanvas" />
          </div>
        </CardContent>
      </Card>

      <div class="grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader class="pb-2">
            <CardTitle class="text-base">{{ $t("sitespeed.transferSizeOverTime") }}</CardTitle>
          </CardHeader>
          <CardContent>
            <div class="h-56">
              <canvas ref="transferSizeChartCanvas" />
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader class="pb-2">
            <CardTitle class="text-base">{{ $t("sitespeed.clsOverTime") }}</CardTitle>
          </CardHeader>
          <CardContent>
            <div class="h-56">
              <canvas ref="clsChartCanvas" />
            </div>
          </CardContent>
        </Card>
      </div>
    </template>

    <!-- Every run is outside the selected timespan or hidden: say so, otherwise
         the three empty charts read as a rendering failure. -->
    <Card v-else-if="showSitespeedData">
      <CardContent class="p-6 text-center text-muted-foreground">
        <icon-fa6-solid:chart-line class="mx-auto mb-2 size-6 opacity-50" />
        <p>{{ $t("sitespeed.noRunsInTimespan") }}</p>
      </CardContent>
    </Card>

    <!-- History table -->
    <Card v-if="environment.sitespeeds?.length" class="overflow-hidden p-0">
      <CardHeader class="p-4 pb-0">
        <CardTitle class="text-base">{{ $t("shopDetail.history") }}</CardTitle>
      </CardHeader>
      <CardContent class="p-0 pt-3">
        <DataTable
          :columns="[
            { key: 'createdAt', name: $t('sitespeed.checkedAt'), sortable: true },
            { key: 'deployment', name: $t('sitespeed.deployment') },
            { key: 'ttfb', name: t('sitespeed.ttfb'), sortable: true },
            { key: 'fullyLoaded', name: t('sitespeed.fullyLoaded'), sortable: true },
            { key: 'largestContentfulPaint', name: t('sitespeed.lcp'), sortable: true },
            { key: 'firstContentfulPaint', name: t('sitespeed.fcp'), sortable: true },
            { key: 'cumulativeLayoutShift', name: t('sitespeed.cls'), sortable: true },
            { key: 'transferSize', name: t('shopDetail.size'), sortable: true },
          ]"
          :data="environment.sitespeeds"
          :row-class="(row) => (isRunHidden(row) ? 'opacity-50' : '')"
        >
          <template #cell-createdAt="{ row }">
            <span class="tabular-nums text-muted-foreground">{{
              formatDateTime(row.createdAt)
            }}</span>
          </template>
          <template #cell-deployment="{ row }">
            <RouterLink
              v-if="row.deployment"
              :to="{
                name: 'account.environments.detail.deployment',
                params: {
                  environmentId: $route.params.environmentId,
                  deploymentId: row.deployment.id,
                },
              }"
              class="text-primary hover:underline"
            >
              {{ row.deployment.name || `#${row.deployment.id}` }}
            </RouterLink>
            <span v-else class="text-muted-foreground">—</span>
          </template>
          <template #cell-ttfb="{ row }">
            <span :class="msColor(row.ttfb, 800, 1800)" class="tabular-nums">{{
              row.ttfb ? `${row.ttfb}ms` : "—"
            }}</span>
          </template>
          <template #cell-fullyLoaded="{ row }">
            <span :class="msColor(row.fullyLoaded, 3000, 6000)" class="tabular-nums">{{
              row.fullyLoaded ? `${row.fullyLoaded}ms` : "—"
            }}</span>
          </template>
          <template #cell-largestContentfulPaint="{ row }">
            <span :class="msColor(row.largestContentfulPaint, 2500, 4000)" class="tabular-nums">{{
              row.largestContentfulPaint ? `${row.largestContentfulPaint}ms` : "—"
            }}</span>
          </template>
          <template #cell-firstContentfulPaint="{ row }">
            <span :class="msColor(row.firstContentfulPaint, 1800, 3000)" class="tabular-nums">{{
              row.firstContentfulPaint ? `${row.firstContentfulPaint}ms` : "—"
            }}</span>
          </template>
          <template #cell-cumulativeLayoutShift="{ row }">
            <span :class="clsColor(row.cumulativeLayoutShift)" class="tabular-nums">{{
              row.cumulativeLayoutShift ?? "—"
            }}</span>
          </template>
          <template #cell-transferSize="{ row }">
            <span class="tabular-nums">{{
              row.transferSize ? formatBytes(row.transferSize) : "—"
            }}</span>
          </template>
          <template #cell-actions-header>
            <Button
              v-if="hiddenRuns.size"
              variant="ghost"
              size="sm"
              class="h-7 text-xs font-normal"
              @click="showAllRuns"
            >
              {{ $t("sitespeed.showAllInChart") }}
            </Button>
          </template>
          <template #cell-actions="{ row }">
            <Button
              variant="ghost"
              size="icon"
              class="size-8 text-muted-foreground hover:text-foreground"
              :title="
                isRunHidden(row) ? $t('sitespeed.showInChart') : $t('sitespeed.hideFromChart')
              "
              :aria-label="
                isRunHidden(row) ? $t('sitespeed.showInChart') : $t('sitespeed.hideFromChart')
              "
              :aria-pressed="isRunHidden(row)"
              @click="toggleRunVisibility(row)"
            >
              <icon-fa6-solid:eye-slash v-if="isRunHidden(row)" class="size-3.5" />
              <icon-fa6-solid:eye v-else class="size-3.5" />
            </Button>
          </template>
        </DataTable>
      </CardContent>
    </Card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted, watch, nextTick, computed } from "vue";
import type { Ref } from "vue";
import { TimeScale } from "chart.js";
import { Chart } from "@/helpers/chart";
import annotationPlugin from "chartjs-plugin-annotation";
import "@/helpers/chartTimeAdapter";
import { formatDateTime } from "@/helpers/formatter";
import { rollingMedian } from "@/helpers/statistics";
import { useEnvironmentDetail } from "@/composables/useEnvironmentDetail";
import { useI18n } from "vue-i18n";

import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Alert, AlertDescription } from "@/components/ui/alert";
import DataTable from "@/components/layout/DataTable.vue";

const { t } = useI18n();
const { environment } = useEnvironmentDetail();

Chart.register(TimeScale, annotationPlugin);

const showSitespeedData = computed(
  () => environment.value?.sitespeedEnabled && (environment.value?.sitespeeds?.length ?? 0) > 0,
);

// ── Chart visibility ──
// Runs the user hid via the eye button in the history table. They stay in the
// table (dimmed) and in the summary cards, and only drop out of the charts, so
// a single outlier run cannot flatten the rest of the curve.
const hiddenRuns = ref(new Set<string>());

function isRunHidden(run: { createdAt: string }): boolean {
  return hiddenRuns.value.has(run.createdAt);
}

function toggleRunVisibility(run: { createdAt: string }) {
  // Replace the Set so the computed chart data and the icons react to the change.
  const next = new Set(hiddenRuns.value);
  if (!next.delete(run.createdAt)) next.add(run.createdAt);
  hiddenRuns.value = next;
}

function showAllRuns() {
  hiddenRuns.value = new Set();
}

// ── Chart timespan ──
// Days of history the charts cover. Runs older than 90 days are pruned
// by the nightly cleanup, so there is nothing beyond that to show.
const timespanDays: Record<string, number> = {
  "7d": 7,
  "30d": 30,
  "90d": 90,
};

const timespan = ref("30d");

const timespanOptions = computed(() => [
  { value: "7d", label: t("sitespeed.last7Days") },
  { value: "30d", label: t("sitespeed.last30Days") },
  { value: "90d", label: t("sitespeed.last90Days") },
]);

const visibleSitespeeds = computed(() => {
  const entries = environment.value?.sitespeeds ?? [];
  const days = timespanDays[timespan.value] ?? 30;
  const cutoff = Date.now() - days * 24 * 60 * 60 * 1000;
  return entries.filter(
    (entry) => !isRunHidden(entry) && new Date(entry.createdAt).getTime() >= cutoff,
  );
});

// Rolling median over the last 7 runs (about a week of daily scrapes), so a
// single outlier run does not hide whether the shop is getting slower.
const MEDIAN_WINDOW_RUNS = 7;
const showTrend = ref(true);

// Latest entry
const latest = computed(() => {
  const entries = environment.value?.sitespeeds;
  if (!entries?.length) return null;
  return entries[0]; // already sorted newest first
});

const previous = computed(() => {
  const entries = environment.value?.sitespeeds;
  if (!entries || entries.length < 2) return null;
  return entries[1];
});

function formatMs(ms: number | null | undefined): string {
  if (ms == null) return "—";
  if (ms >= 1000) return `${(ms / 1000).toFixed(1)}s`;
  return `${ms}ms`;
}

function formatBytes(bytes: number, decimals = 1): string {
  if (bytes === 0) return "0 B";
  const k = 1024;
  const sizes = ["B", "KB", "MB", "GB"];
  const i = Math.floor(Math.log(bytes) / Math.log(k));
  return `${parseFloat((bytes / Math.pow(k, i)).toFixed(decimals))} ${sizes[i]}`;
}

function delta(
  current: number | null | undefined,
  prev: number | null | undefined,
): { text: string; good: boolean } | null {
  if (current == null || prev == null || prev === 0) return null;
  const diff = current - prev;
  const pct = Math.round((diff / prev) * 100);
  if (pct === 0) return null;
  return { text: `${pct > 0 ? "+" : ""}${pct}%`, good: diff < 0 };
}

// Color helpers for Core Web Vitals thresholds
function msColor(val: number | null | undefined, good: number, poor: number): string {
  if (val == null) return "text-muted-foreground";
  if (val <= good) return "text-success";
  if (val <= poor) return "text-warning";
  return "text-destructive";
}

function clsColor(val: number | null | undefined): string {
  if (val == null) return "text-muted-foreground";
  if (val <= 0.1) return "text-success";
  if (val <= 0.25) return "text-warning";
  return "text-destructive";
}

const metricCards = computed(() => {
  if (!latest.value) return [];
  const prev = previous.value;

  const cards = [
    {
      label: t("sitespeed.ttfb"),
      value: formatMs(latest.value.ttfb),
      color: msColor(latest.value.ttfb, 800, 1800),
      ...(() => {
        const d = delta(latest.value!.ttfb, prev?.ttfb);
        return d ? { delta: d.text, deltaColor: d.good ? "text-success" : "text-destructive" } : {};
      })(),
    },
    {
      label: t("sitespeed.fullyLoaded"),
      value: formatMs(latest.value.fullyLoaded),
      color: msColor(latest.value.fullyLoaded, 3000, 6000),
      ...(() => {
        const d = delta(latest.value!.fullyLoaded, prev?.fullyLoaded);
        return d ? { delta: d.text, deltaColor: d.good ? "text-success" : "text-destructive" } : {};
      })(),
    },
    {
      label: t("sitespeed.lcp"),
      value: formatMs(latest.value.largestContentfulPaint),
      color: msColor(latest.value.largestContentfulPaint, 2500, 4000),
      ...(() => {
        const d = delta(latest.value!.largestContentfulPaint, prev?.largestContentfulPaint);
        return d ? { delta: d.text, deltaColor: d.good ? "text-success" : "text-destructive" } : {};
      })(),
    },
    {
      label: t("sitespeed.fcp"),
      value: formatMs(latest.value.firstContentfulPaint),
      color: msColor(latest.value.firstContentfulPaint, 1800, 3000),
      ...(() => {
        const d = delta(latest.value!.firstContentfulPaint, prev?.firstContentfulPaint);
        return d ? { delta: d.text, deltaColor: d.good ? "text-success" : "text-destructive" } : {};
      })(),
    },
    {
      label: t("sitespeed.cls"),
      value:
        latest.value.cumulativeLayoutShift != null
          ? String(latest.value.cumulativeLayoutShift)
          : "—",
      color: clsColor(latest.value.cumulativeLayoutShift),
    },
    {
      label: t("sitespeed.transferSize"),
      value: latest.value.transferSize ? formatBytes(latest.value.transferSize) : "—",
      color: "",
      ...(() => {
        const d = delta(latest.value!.transferSize, prev?.transferSize);
        return d ? { delta: d.text, deltaColor: d.good ? "text-success" : "text-destructive" } : {};
      })(),
    },
  ];
  return cards;
});

// ── Charts ──

type SitespeedChart = Chart<"line", { x: number; y: number | null }[]>;

const timeChartCanvas = ref<HTMLCanvasElement | null>(null);
const timeChartInstance = ref<SitespeedChart | null>(null);
const transferSizeChartCanvas = ref<HTMLCanvasElement | null>(null);
const transferSizeChartInstance = ref<SitespeedChart | null>(null);
const clsChartCanvas = ref<HTMLCanvasElement | null>(null);
const clsChartInstance = ref<SitespeedChart | null>(null);

const deploymentMarkers = computed(() => {
  const map = new Map<number, { id: number; name: string; timestamp: number }>();
  visibleSitespeeds.value.forEach((item) => {
    if (item.deployment?.id && !map.has(item.deployment.id)) {
      map.set(item.deployment.id, {
        id: item.deployment.id,
        name: item.deployment.name || `#${item.deployment.id}`,
        timestamp: new Date(item.createdAt).getTime(),
      });
    }
  });
  return Array.from(map.values()).sort((a, b) => a.timestamp - b.timestamp);
});

interface SitespeedDataItem {
  createdAt: string;
  deployment?: { id: number; name: string } | null;
  ttfb?: number | null;
  fullyLoaded?: number | null;
  largestContentfulPaint?: number | null;
  firstContentfulPaint?: number | null;
  cumulativeLayoutShift?: number | null;
  transferSize?: number | null;
}

interface ChartConfig {
  canvasRef: Ref<HTMLCanvasElement | null>;
  chartInstance: Ref<SitespeedChart | null>;
  title: string;
  yAxisLabel: string;
  roundMedian: (value: number) => number;
  datasets: Array<{
    label: string;
    // null for a missing metric, so the median skips it instead of counting a 0.
    valueFormatter: (item: SitespeedDataItem) => number | null;
    tooltipFormatter: (value: number) => string;
  }>;
}

// Explicit colors, since Chart.js would otherwise color by dataset index and the
// median datasets would shift them. The median reuses its metric's color at ~60% alpha.
const chartColors = ["#36a2eb", "#ff6384", "#ff9f40", "#ffcd56"];

const chartConfigs: ChartConfig[] = [
  {
    canvasRef: timeChartCanvas,
    chartInstance: timeChartInstance,
    title: t("sitespeed.performanceOverTime"),
    yAxisLabel: t("sitespeed.timeMs"),
    roundMedian: Math.round,
    datasets: [
      {
        label: t("sitespeed.ttfb"),
        valueFormatter: (i) => i.ttfb ?? null,
        tooltipFormatter: (v) => `${v}ms`,
      },
      {
        label: t("sitespeed.fullyLoaded"),
        valueFormatter: (i) => i.fullyLoaded ?? null,
        tooltipFormatter: (v) => `${v}ms`,
      },
      {
        label: t("sitespeed.lcp"),
        valueFormatter: (i) => i.largestContentfulPaint ?? null,
        tooltipFormatter: (v) => `${v}ms`,
      },
      {
        label: t("sitespeed.fcp"),
        valueFormatter: (i) => i.firstContentfulPaint ?? null,
        tooltipFormatter: (v) => `${v}ms`,
      },
    ],
  },
  {
    canvasRef: transferSizeChartCanvas,
    chartInstance: transferSizeChartInstance,
    title: t("sitespeed.transferSizeOverTime"),
    yAxisLabel: t("sitespeed.sizeKb"),
    roundMedian: Math.round,
    datasets: [
      {
        label: t("sitespeed.transferSize"),
        valueFormatter: (i) => (i.transferSize != null ? Math.round(i.transferSize / 1024) : null),
        tooltipFormatter: (v) => `${v} KB`,
      },
    ],
  },
  {
    canvasRef: clsChartCanvas,
    chartInstance: clsChartInstance,
    title: t("sitespeed.clsOverTime"),
    yAxisLabel: t("sitespeed.clsScore"),
    roundMedian: (v) => Math.round(v * 1000) / 1000,
    datasets: [
      {
        label: t("sitespeed.cls"),
        valueFormatter: (i) => i.cumulativeLayoutShift ?? null,
        tooltipFormatter: (v) => `${v}`,
      },
    ],
  },
];

function createChart(config: ChartConfig) {
  if (!config.canvasRef.value) return;
  config.chartInstance.value?.destroy();

  const ctx = config.canvasRef.value.getContext("2d");
  if (!ctx) return;

  const sorted = [...visibleSitespeeds.value].sort(
    (a, b) => new Date(a.createdAt).getTime() - new Date(b.createdAt).getTime(),
  );
  // Oldest first and not cut to the timespan, so the median at the left edge also
  // has earlier runs behind it. The visible runs are its tail.
  const history = (environment.value?.sitespeeds ?? []).filter((r) => !isRunHidden(r)).reverse();

  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const annotations: Record<string, any> = {};
  deploymentMarkers.value.forEach((d) => {
    annotations[`deployment-${d.id}`] = {
      type: "line",
      xMin: d.timestamp,
      xMax: d.timestamp,
      borderColor: "rgba(99, 102, 241, 0.8)",
      borderWidth: 2,
      borderDash: [5, 5],
      label: {
        display: true,
        content: d.name,
        position: "start",
        backgroundColor: "rgba(99, 102, 241, 0.8)",
        color: "white",
        font: { size: 10 },
        rotation: 0,
        yAdjust: -10,
      },
    };
  });

  config.chartInstance.value = new Chart(ctx, {
    type: "line",
    data: {
      datasets: [
        ...config.datasets.map((ds, i) => ({
          label: ds.label,
          borderColor: chartColors[i],
          backgroundColor: chartColors[i],
          data: sorted.map((item) => ({
            x: new Date(item.createdAt).getTime(),
            y: ds.valueFormatter(item) ?? 0,
          })),
        })),
        ...(showTrend.value ? config.datasets : []).map((ds, i) => {
          const medians = rollingMedian(history.map(ds.valueFormatter), MEDIAN_WINDOW_RUNS)
            .slice(history.length - sorted.length)
            .map((median) => (median == null ? null : config.roundMedian(median)));
          return {
            label: t("sitespeed.medianLabel", { label: ds.label }),
            borderColor: chartColors[i] + "99",
            backgroundColor: chartColors[i] + "99",
            borderWidth: 1.5,
            pointRadius: 0,
            data: sorted.map((item, j) => ({
              x: new Date(item.createdAt).getTime(),
              y: medians[j],
            })),
          };
        }),
      ],
    },
    options: {
      responsive: true,
      maintainAspectRatio: false,
      // Draw synchronously: the entry animation could leave the data series
      // unpainted when the chart was created just before layout settled.
      animation: false,
      interaction: { mode: "index", intersect: false },
      plugins: {
        annotation: { annotations },
        title: { display: false },
        legend: { display: true, position: "top" },
        tooltip: {
          callbacks: {
            label: (ctx) =>
              `${ctx.dataset.label}: ${config.datasets[ctx.datasetIndex % config.datasets.length].tooltipFormatter(ctx.parsed.y ?? 0)}`,
            title: (items) =>
              items.length && items[0].parsed.x != null
                ? new Date(items[0].parsed.x).toLocaleString()
                : "",
          },
        },
      },
      scales: {
        x: {
          type: "time",
          // No fixed unit: a short timespan can hold several runs of the same day,
          // which a day unit collapses into a single unlabelled tick. minUnit keeps
          // it from going down to seconds, and the tick cap keeps the axis readable
          // whether it spans an hour or a year.
          time: {
            minUnit: "minute",
            displayFormats: { minute: "MMM dd HH:mm", hour: "MMM dd HH:mm", day: "MMM dd" },
          },
          ticks: { autoSkip: true, maxTicksLimit: 8, maxRotation: 0 },
          title: { display: false },
        },
        y: { beginAtZero: true, title: { display: true, text: config.yAxisLabel } },
      },
    },
  });
}

function createAllCharts() {
  chartConfigs.forEach((c) => createChart(c));
}

// Recreate the charts once the canvases are actually laid out. On a tab switch
// the environment data is already loaded, so the data watch below never fires and
// onMounted alone can run before the v-if'd canvases have a measured size. If a
// chart is created before layout settles, Chart.js paints the axes but the data
// series never appears (the bug this view had: blank charts until a reload).
// Waiting for the canvas to report a real size before creating avoids that.
async function renderCharts() {
  if (!showSitespeedData.value) return;
  await nextTick();

  const waitForLayout = (attempt = 0) => {
    const el = timeChartCanvas.value;
    // The canvas reports 0 until its parent (h-72/h-56) is laid out.
    if (el && el.clientWidth > 0 && el.clientHeight > 0) {
      createAllCharts();
    } else if (attempt < 30) {
      requestAnimationFrame(() => waitForLayout(attempt + 1));
    }
  };
  requestAnimationFrame(() => waitForLayout());
}

onMounted(renderCharts);

onUnmounted(() => {
  chartConfigs.forEach((c) => c.chartInstance.value?.destroy());
});

watch(
  () => environment.value?.sitespeeds,
  () => void renderCharts(),
  { deep: true },
);

watch([hiddenRuns, timespan, showTrend], () => void renderCharts());
</script>
