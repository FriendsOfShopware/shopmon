import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { mount, flushPromises, enableAutoUnmount } from "@vue/test-utils";
import { ref } from "vue";
import type { ChartConfiguration } from "chart.js";

// Chart.js needs a real canvas, so record the configs it would render instead.
const chartConfigs: ChartConfiguration[] = [];

vi.mock("chart.js", () => {
  class ChartStub {
    static register = vi.fn();
    config: ChartConfiguration;
    constructor(_ctx: unknown, config: ChartConfiguration) {
      this.config = config;
      chartConfigs.push(config);
    }
    destroy() {}
  }
  // The app registers individual components (see helpers/chart.ts).
  const part = {};
  return {
    Chart: ChartStub,
    CategoryScale: part,
    Filler: part,
    Legend: part,
    LinearScale: part,
    LineController: part,
    LineElement: part,
    PointElement: part,
    TimeScale: part,
    Title: part,
    Tooltip: part,
  };
});
vi.mock("chartjs-plugin-annotation", () => ({ default: {} }));
vi.mock("@/helpers/chartTimeAdapter", () => ({}));

// Unmount between tests: a still-mounted component keeps watching the shared
// `environment` ref and would render stale charts into `chartConfigs`.
enableAutoUnmount(afterEach);

const DAY = 24 * 60 * 60 * 1000;

function daysAgo(days: number): string {
  return new Date(Date.now() - days * DAY).toISOString();
}

// Two runs inside the default 30 day window, one far outside it.
const recentRun = {
  createdAt: daysAgo(1),
  ttfb: 100,
  fullyLoaded: 1000,
  largestContentfulPaint: 900,
  firstContentfulPaint: 800,
  cumulativeLayoutShift: 0.01,
  transferSize: 1024,
};
const secondRecentRun = {
  createdAt: daysAgo(5),
  ttfb: 200,
  fullyLoaded: 2000,
  largestContentfulPaint: 1900,
  firstContentfulPaint: 1800,
  cumulativeLayoutShift: 0.02,
  transferSize: 2048,
};
const oldRun = {
  createdAt: daysAgo(60),
  ttfb: 300,
  fullyLoaded: 3000,
  largestContentfulPaint: 2900,
  firstContentfulPaint: 2800,
  cumulativeLayoutShift: 0.03,
  transferSize: 3072,
};

const environment = ref<Record<string, unknown> | null>(null);

vi.mock("@/composables/useEnvironmentDetail", () => ({
  useEnvironmentDetail: () => ({ environment }),
}));

import DetailSitespeed from "./DetailSitespeed.vue";

// The component only builds its charts once the canvas reports a real size,
// which jsdom never does on its own.
function stubCanvasLayout() {
  for (const prop of ["clientWidth", "clientHeight"]) {
    Object.defineProperty(HTMLCanvasElement.prototype, prop, {
      configurable: true,
      get: () => 600,
    });
  }
  HTMLCanvasElement.prototype.getContext = vi.fn(
    () => ({}) as unknown as CanvasRenderingContext2D,
  ) as unknown as HTMLCanvasElement["getContext"];
}

/** x values (timestamps) of the first dataset of the most recent chart render. */
function lastChartTimestamps(): number[] {
  const config = chartConfigs[chartConfigs.length - 1];
  const points = config.data.datasets[0].data as Array<{ x: number }>;
  return points.map((point) => point.x);
}

/** Dataset counts of the three charts (performance, transfer size, CLS) of the most recent render. */
function lastRenderDatasetCounts(): number[] {
  return chartConfigs.slice(-3).map((config) => config.data.datasets.length);
}

async function settleCharts() {
  // Flush Vue reactivity + microtask-backed requestAnimationFrame callbacks.
  await flushPromises();
  await flushPromises();
}

function mountComponent() {
  return mount(DetailSitespeed);
}

describe("DetailSitespeed", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
      queueMicrotask(() => cb(0));
      return 0;
    });
    chartConfigs.length = 0;
    stubCanvasLayout();
    environment.value = {
      id: 1,
      sitespeedEnabled: true,
      sitespeedDetailUrl: "https://sitespeed.example/result/index.html",
      sitespeeds: [recentRun, secondRecentRun, oldRun],
    };
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("renders a visibility toggle for every history row", async () => {
    const wrapper = mountComponent();
    await settleCharts();

    const toggles = wrapper.findAll('button[aria-label="Hide this run from the charts"]');
    expect(toggles).toHaveLength(3);
  });

  it("defaults the timespan to the last 30 days", async () => {
    const wrapper = mountComponent();
    await settleCharts();

    expect(wrapper.text()).toContain("Last 30 days");
    // The 60 day old run is outside the default window.
    expect(lastChartTimestamps()).toEqual([
      new Date(secondRecentRun.createdAt).getTime(),
      new Date(recentRun.createdAt).getTime(),
    ]);
  });

  it("drops a hidden run from the charts and keeps it in the table", async () => {
    const wrapper = mountComponent();
    await settleCharts();

    await wrapper.findAll('button[aria-label="Hide this run from the charts"]')[0].trigger("click");
    await settleCharts();

    expect(lastChartTimestamps()).toEqual([new Date(secondRecentRun.createdAt).getTime()]);
    expect(wrapper.findAll("tbody tr")).toHaveLength(3);
    expect(wrapper.findAll("tbody tr")[0].classes()).toContain("opacity-50");
  });

  it("flips the toggle to a show action once a run is hidden", async () => {
    const wrapper = mountComponent();
    await settleCharts();

    await wrapper.findAll('button[aria-label="Hide this run from the charts"]')[0].trigger("click");
    await settleCharts();

    const toggle = wrapper.findAll("tbody tr")[0].find("button");
    expect(toggle.attributes("aria-label")).toBe("Show this run in the charts");
    expect(toggle.attributes("aria-pressed")).toBe("true");
  });

  it("restores every hidden run via 'Show all runs'", async () => {
    const wrapper = mountComponent();
    await settleCharts();

    await wrapper.findAll('button[aria-label="Hide this run from the charts"]')[0].trigger("click");
    await settleCharts();

    const showAll = wrapper.findAll("button").find((button) => button.text() === "Show all runs");
    expect(showAll).toBeTruthy();

    await showAll!.trigger("click");
    await settleCharts();

    expect(lastChartTimestamps()).toEqual([
      new Date(secondRecentRun.createdAt).getTime(),
      new Date(recentRun.createdAt).getTime(),
    ]);
    expect(wrapper.findAll("button").find((button) => button.text() === "Show all runs")).toBe(
      undefined,
    );
  });

  it("explains an empty result instead of rendering blank charts", async () => {
    environment.value = { ...environment.value, sitespeeds: [oldRun] };
    const wrapper = mountComponent();
    await settleCharts();

    // The single run is 60 days old, so the default 30 day window is empty.
    expect(wrapper.find("canvas").exists()).toBe(false);
    expect(wrapper.text()).toContain("No runs in the selected timespan");

    (wrapper.vm as unknown as { timespan: string }).timespan = "90d";
    await settleCharts();

    expect(wrapper.find("canvas").exists()).toBe(true);
    expect(wrapper.text()).not.toContain("No runs in the selected timespan");
  });

  it("includes older runs when the timespan is widened", async () => {
    const wrapper = mountComponent();
    await settleCharts();

    // The Select renders a listbox only when opened, so drive the model directly.
    (wrapper.vm as unknown as { timespan: string }).timespan = "90d";
    await settleCharts();

    expect(lastChartTimestamps()).toEqual([
      new Date(oldRun.createdAt).getTime(),
      new Date(secondRecentRun.createdAt).getTime(),
      new Date(recentRun.createdAt).getTime(),
    ]);
  });

  it("adds a rolling median per metric that reaches back before the timespan", async () => {
    mountComponent();
    await settleCharts();

    expect(lastRenderDatasetCounts()).toEqual([8, 2, 2]);
    // Only the two runs inside 30 days are plotted, but the first median also
    // includes the 60 day old run: median(300, 200) = 250.
    const ttfbMedian = chartConfigs[chartConfigs.length - 3].data.datasets[4];
    expect(ttfbMedian.label).toBe("TTFB (median)");
    expect((ttfbMedian.data as Array<{ y: number }>).map((point) => point.y)).toEqual([250, 200]);
    // The median datasets come after the raw ones and reuse their metric's unit.
    const label = chartConfigs[chartConfigs.length - 3].options?.plugins?.tooltip?.callbacks
      ?.label as unknown as (ctx: unknown) => string;
    expect(label({ dataset: ttfbMedian, datasetIndex: 4, parsed: { y: 250 } })).toBe(
      "TTFB (median): 250ms",
    );
  });

  it("leaves hidden runs out of the median", async () => {
    const wrapper = mountComponent();
    await settleCharts();

    // The table lists every run newest first, so row 3 is the 60 day old run.
    await wrapper.findAll('button[aria-label="Hide this run from the charts"]')[2].trigger("click");
    await settleCharts();

    const ttfbMedian = chartConfigs[chartConfigs.length - 3].data.datasets[4];
    expect((ttfbMedian.data as Array<{ y: number }>).map((point) => point.y)).toEqual([200, 150]);
  });

  it("plots a missing metric as 0 but leaves it out of the median", async () => {
    environment.value = {
      ...environment.value,
      sitespeeds: [{ ...recentRun, ttfb: null, transferSize: 0 }, secondRecentRun, oldRun],
    };
    mountComponent();
    await settleCharts();

    const [ttfb, , , , ttfbMedian] = chartConfigs[chartConfigs.length - 3].data.datasets;
    expect((ttfb.data as Array<{ y: number }>).map((point) => point.y)).toEqual([200, 0]);
    expect((ttfbMedian.data as Array<{ y: number }>).map((point) => point.y)).toEqual([250, 250]);
    // A reported 0 is a value, not a missing metric: median(3, 2, 0) KB = 2.
    const transferMedian = chartConfigs[chartConfigs.length - 2].data.datasets[1];
    expect((transferMedian.data as Array<{ y: number }>).map((point) => point.y)).toEqual([3, 2]);
  });

  it("drops the median lines when the trend is switched off", async () => {
    const wrapper = mountComponent();
    await settleCharts();

    await wrapper.find('button[role="switch"]').trigger("click");
    await settleCharts();

    expect(lastRenderDatasetCounts()).toEqual([4, 1, 1]);
  });
  it("only links to the external report once a successful run exists", async () => {
    environment.value!.sitespeeds = [];
    const wrapper = mountComponent();
    await settleCharts();
    expect(wrapper.find('a[href="https://sitespeed.example/result/index.html"]').exists()).toBe(
      false,
    );
    environment.value!.sitespeeds = [recentRun];
    await settleCharts();
    expect(wrapper.find('a[href="https://sitespeed.example/result/index.html"]').exists()).toBe(
      true,
    );
  });
});
