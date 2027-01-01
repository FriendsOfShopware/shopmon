import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";

enableAutoUnmount(afterEach);

const updateUptimeSettings = vi.fn();
const createUptimeMaintenance = vi.fn();
const deleteUptimeMaintenance = vi.fn();
vi.mock("@/api/generated", () => ({
  updateUptimeSettings: (...args: unknown[]) => updateUptimeSettings(...args),
  createUptimeMaintenance: (...args: unknown[]) => createUptimeMaintenance(...args),
  deleteUptimeMaintenance: (...args: unknown[]) => deleteUptimeMaintenance(...args),
}));
const alert = { success: vi.fn(), error: vi.fn() };
vi.mock("@/composables/useAlert", () => ({ useAlert: () => alert }));

import UptimeSettings from "./UptimeSettings.vue";

function history(overrides: Record<string, unknown> = {}) {
  return {
    availability30d: null,
    availability90d: null,
    days: [],
    hours: [],
    incidents: [],
    intervalSeconds: null,
    defaultIntervalSeconds: 300,
    intervalChoices: [60, 120, 300, 600],
    maintenance: [],
    inMaintenance: false,
    incidentCount: 0,
    enabled: true,
    // The windows below are compared on this clock, so the tests don't
    // depend on today's date.
    serverTime: "2027-01-12T21:00:00Z",
    ...overrides,
  };
}

const reload = vi.fn<(environmentId: number) => Promise<boolean | null>>();

function mountSettings(overrides: Record<string, unknown> = {}) {
  return mount(UptimeSettings, {
    props: { environmentId: 7, history: history(overrides), reload },
  });
}

describe("UptimeSettings", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    updateUptimeSettings.mockResolvedValue({});
    createUptimeMaintenance.mockResolvedValue({ data: { id: 1 } });
    deleteUptimeMaintenance.mockResolvedValue({});
    reload.mockResolvedValue(true);
  });

  it("saves the interval only after it changed", async () => {
    const wrapper = mountSettings({ intervalSeconds: 60 });
    const save = wrapper.get('[data-test="uptime-interval-save"]');
    expect(save.attributes("disabled")).toBeDefined();

    (wrapper.vm as unknown as { interval: string }).interval = "default";
    await flushPromises();
    await save.trigger("click");
    await flushPromises();
    expect(updateUptimeSettings).toHaveBeenCalledWith({
      path: { environmentId: 7 },
      body: { intervalSeconds: null },
    });
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("sends a new maintenance window in UTC", async () => {
    const wrapper = mountSettings();
    await wrapper.get("#uptime-maintenance-start").setValue("2027-01-12T22:00");
    await wrapper.get("#uptime-maintenance-end").setValue("2027-01-13T01:00");
    await wrapper.get("#uptime-maintenance-reason").setValue("  Shopware update ");
    await wrapper.get("form").trigger("submit");
    await flushPromises();

    expect(createUptimeMaintenance).toHaveBeenCalledWith({
      path: { environmentId: 7 },
      body: {
        startsAt: new Date("2027-01-12T22:00").toISOString(),
        endsAt: new Date("2027-01-13T01:00").toISOString(),
        reason: "Shopware update",
      },
    });
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("shows the API's message when a window is refused", async () => {
    createUptimeMaintenance.mockResolvedValue({
      error: { message: "a window can last at most 7 days" },
    });
    const wrapper = mountSettings();
    await wrapper.get("#uptime-maintenance-start").setValue("2027-01-12T22:00");
    await wrapper.get("#uptime-maintenance-end").setValue("2027-01-30T01:00");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(alert.error).toHaveBeenCalledWith("a window can last at most 7 days");
    expect(reload).not.toHaveBeenCalled();
  });

  it("removes a window", async () => {
    const wrapper = mountSettings({
      maintenance: [
        {
          id: 4,
          startsAt: "2027-01-12T22:00:00Z",
          endsAt: "2027-01-13T01:00:00Z",
          reason: null,
          createdByName: "Owner",
        },
      ],
    });
    expect(wrapper.findAll('[data-test="uptime-maintenance"]')).toHaveLength(1);
    await wrapper.get('[data-test="uptime-maintenance-remove"]').trigger("click");
    await flushPromises();
    expect(deleteUptimeMaintenance).toHaveBeenCalledWith({
      path: { environmentId: 7, maintenanceId: 4 },
    });
  });

  it("clears the saved window from the form and reports it when the reload fails", async () => {
    reload.mockResolvedValue(false);
    const wrapper = mountSettings();
    await wrapper.get("#uptime-maintenance-start").setValue("2027-01-12T22:00");
    await wrapper.get("#uptime-maintenance-end").setValue("2027-01-13T01:00");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(alert.success).not.toHaveBeenCalled();
    expect(alert.error).toHaveBeenCalled();
    // The window was saved, so submitting again would add it twice.
    expect((wrapper.get("#uptime-maintenance-start").element as HTMLInputElement).value).toBe("");
  });

  it("locks the form while a window is saved, so a new draft is not lost", async () => {
    let finish: (v: unknown) => void = () => {};
    createUptimeMaintenance.mockImplementationOnce(
      () => new Promise((resolve) => (finish = resolve)),
    );
    const wrapper = mountSettings();
    await wrapper.get("#uptime-maintenance-start").setValue("2027-01-12T22:00");
    await wrapper.get("#uptime-maintenance-end").setValue("2027-01-13T01:00");
    await wrapper.get("form").trigger("submit");
    for (const id of ["start", "end", "reason"]) {
      expect(wrapper.get(`#uptime-maintenance-${id}`).attributes("disabled")).toBeDefined();
    }
    finish({ data: { id: 2 } });
    await flushPromises();
    expect(wrapper.get("#uptime-maintenance-start").attributes("disabled")).toBeUndefined();
  });

  it("reports nothing when the page moved to another environment", async () => {
    reload.mockResolvedValue(null);
    const wrapper = mountSettings();
    await wrapper.get("#uptime-maintenance-start").setValue("2027-01-12T22:00");
    await wrapper.get("#uptime-maintenance-end").setValue("2027-01-13T01:00");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(reload).toHaveBeenCalledWith(7);
    expect(alert.success).not.toHaveBeenCalled();
    expect(alert.error).not.toHaveBeenCalled();
  });

  it("keeps a window the server still runs when the browser clock is ahead", async () => {
    const wrapper = mountSettings({
      serverTime: "2027-01-13T00:55:00Z",
      maintenance: [
        {
          id: 4,
          startsAt: "2027-01-12T22:00:00Z",
          endsAt: "2027-01-13T01:00:00Z",
          reason: null,
          createdByName: "Owner",
        },
      ],
    });
    // Whatever the browser's clock says, the server has 5 minutes to go.
    expect(wrapper.findAll('[data-test="uptime-maintenance"]')).toHaveLength(1);
  });
});
