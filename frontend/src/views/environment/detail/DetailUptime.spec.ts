import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { reactive, ref } from "vue";

enableAutoUnmount(afterEach);

const getEnvironmentUptimeHistory = vi.fn();
vi.mock("@/api/generated", () => ({
  getEnvironmentUptimeHistory: (...args: unknown[]) => getEnvironmentUptimeHistory(...args),
}));

const routeParams = reactive({ environmentId: "7" });
vi.mock("vue-router", () => ({ useRoute: () => ({ params: routeParams }) }));
vi.mock("@/composables/useAlert", () => ({
  useAlert: () => ({ success: vi.fn(), error: vi.fn() }),
}));
const environment = ref<unknown>({ uptime: { status: "up", lastLatencyMs: 120 } });
vi.mock("@/composables/useEnvironmentDetail", () => ({
  useEnvironmentDetail: () => ({ environment }),
}));

import DetailUptime from "./DetailUptime.vue";

function days(count: number, availability: (i: number) => number | null) {
  return Array.from({ length: count }, (_, i) => {
    const a = availability(i);
    return {
      date: `2026-10-${String((i % 28) + 1).padStart(2, "0")}`,
      checks: a === null ? 0 : 288,
      downtimeSeconds: a === null ? 0 : Math.round((1 - a) * 86400),
      availability: a,
    };
  });
}

function hours() {
  return Array.from({ length: 24 }, (_, i) => ({
    hour: `2027-01-10T${String(i).padStart(2, "0")}:00:00Z`,
    checks: 12,
    failed: i === 5 ? 1 : 0,
    avgLatencyMs: i === 3 ? null : 100 + i * 10,
    maxLatencyMs: i === 3 ? null : 200 + i * 10,
  }));
}

function history(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      availability30d: 0.99931,
      availability90d: 0.9998,
      days: days(90, (i) => (i < 10 ? null : i === 50 ? 0.98 : i === 70 ? 0.995 : 1)),
      hours: hours(),
      incidents: [
        {
          id: 2,
          startedAt: "2027-01-09T23:00:00Z",
          resolvedAt: null,
          durationSeconds: 1800,
          statusCode: 503,
          error: null,
        },
        {
          id: 1,
          startedAt: "2026-12-01T10:00:00Z",
          resolvedAt: "2026-12-01T10:45:00Z",
          durationSeconds: 2700,
          statusCode: null,
          error: "timeout",
        },
      ],
      intervalSeconds: null,
      defaultIntervalSeconds: 300,
      intervalChoices: [60, 120, 300, 600],
      maintenance: [],
      inMaintenance: false,
      incidentCount: 2,
      enabled: true,
      ...overrides,
    },
  };
}

async function mountView() {
  const wrapper = mount(DetailUptime);
  await flushPromises();
  return wrapper;
}

describe("DetailUptime", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    getEnvironmentUptimeHistory.mockResolvedValue(history());
  });

  it("loads the history of the environment in the route", async () => {
    await mountView();
    expect(getEnvironmentUptimeHistory).toHaveBeenCalledWith({ path: { environmentId: 7 } });
  });

  it("colours each day by its downtime", async () => {
    const wrapper = await mountView();
    const tones = wrapper.findAll('[data-test="uptime-day"]').map((d) => d.attributes("data-tone"));
    expect(tones).toHaveLength(90);
    expect(tones[0]).toBe("none");
    expect(tones[50]).toBe("major");
    expect(tones[70]).toBe("minor");
    expect(tones[89]).toBe("up");
  });

  it("shows availability without rounding it up", async () => {
    const wrapper = await mountView();
    expect(wrapper.get('[data-test="uptime-30d"]').text()).toBe("99.931%");
  });

  it("leaves a gap for hours without an answered check", async () => {
    const wrapper = await mountView();
    expect(wrapper.findAll('[data-test="uptime-latency-bar"]')).toHaveLength(23);
  });

  it("lists outages with the open one marked as ongoing", async () => {
    const wrapper = await mountView();
    const rows = wrapper.findAll('[data-test="uptime-incident"]');
    expect(rows).toHaveLength(2);
    expect(rows[0]!.text()).toContain("30 min");
    expect(rows[0]!.text()).toContain("HTTP 503");
    expect(rows[1]!.text()).toContain("45 min");
    expect(rows[1]!.text()).toContain("timeout");
  });

  it("says when a maintenance window is running", async () => {
    expect((await mountView()).find('[data-test="uptime-in-maintenance"]').exists()).toBe(false);
    const running = {
      id: 1,
      startsAt: new Date(Date.now() - 60_000).toISOString(),
      endsAt: new Date(Date.now() + 60_000).toISOString(),
      reason: null,
      createdByName: null,
    };
    getEnvironmentUptimeHistory.mockResolvedValue(history({ maintenance: [running] }));
    expect((await mountView()).find('[data-test="uptime-in-maintenance"]').exists()).toBe(true);
  });

  it("shows a window that starts while the page is open", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "Date"] });
    try {
      const upcoming = {
        id: 1,
        startsAt: new Date(Date.now() + 60_000).toISOString(),
        endsAt: new Date(Date.now() + 3_600_000).toISOString(),
        reason: null,
        createdByName: null,
      };
      getEnvironmentUptimeHistory.mockResolvedValue(history({ maintenance: [upcoming] }));
      const wrapper = await mountView();
      expect(wrapper.find('[data-test="uptime-in-maintenance"]').exists()).toBe(false);
      await vi.advanceTimersByTimeAsync(90_000);
      expect(wrapper.find('[data-test="uptime-in-maintenance"]').exists()).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it("never shows one environment's settings for another", async () => {
    const wrapper = await mountView();
    expect(wrapper.findComponent({ name: "UptimeSettings" }).props("environmentId")).toBe(7);
    let resolve: (v: unknown) => void = () => {};
    getEnvironmentUptimeHistory.mockReturnValueOnce(new Promise((r) => (resolve = r)));
    routeParams.environmentId = "8";
    await flushPromises();
    expect(wrapper.findComponent({ name: "UptimeSettings" }).exists()).toBe(false);
    resolve(history());
    await flushPromises();
    expect(wrapper.findComponent({ name: "UptimeSettings" }).props("environmentId")).toBe(8);
    routeParams.environmentId = "7";
    await flushPromises();
  });

  it("shows the tooltip of a hovered day", async () => {
    const wrapper = await mountView();
    await wrapper.findAll('[data-test="uptime-day"]')[50]!.trigger("mouseenter");
    expect(wrapper.get('[role="tooltip"]').text()).toContain("98%");
  });

  it("shows the UTC date of a day in every time zone", async () => {
    getEnvironmentUptimeHistory.mockResolvedValue(
      history({
        days: days(90, () => 1).map((d, i) => (i === 50 ? { ...d, date: "2027-01-10" } : d)),
      }),
    );
    const wrapper = await mountView();
    await wrapper.findAll('[data-test="uptime-day"]')[50]!.trigger("mouseenter");
    expect(wrapper.get('[role="tooltip"]').text()).toContain("10.01.2027");
  });

  it("offers a retry when the request fails", async () => {
    getEnvironmentUptimeHistory.mockResolvedValueOnce({ data: undefined, error: { status: 500 } });
    const wrapper = await mountView();
    expect(wrapper.find('[data-test="uptime-load-failed"]').exists()).toBe(true);

    await wrapper.get('[data-test="uptime-load-failed"] button').trigger("click");
    await flushPromises();
    expect(getEnvironmentUptimeHistory).toHaveBeenCalledTimes(2);
    expect(wrapper.find('[data-test="uptime-load-failed"]').exists()).toBe(false);
    expect(wrapper.findAll('[data-test="uptime-day"]')).toHaveLength(90);
  });

  it("counts every outage even when only the newest are listed", async () => {
    getEnvironmentUptimeHistory.mockResolvedValue(history({ incidentCount: 140 }));
    const wrapper = await mountView();
    expect(wrapper.get('[data-test="uptime-incident-count"]').text()).toBe("140");
    expect(wrapper.find('[data-test="uptime-incidents-shown"]').exists()).toBe(true);
  });

  it("says when checks are switched off", async () => {
    getEnvironmentUptimeHistory.mockResolvedValue(history({ enabled: false }));
    const wrapper = await mountView();
    expect(wrapper.find('[data-test="uptime-paused"]').exists()).toBe(true);
    expect(wrapper.get('[data-test="uptime-current"]').text()).not.toContain("120");
  });
});
