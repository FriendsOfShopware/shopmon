import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from "@vue/test-utils";
import { ref } from "vue";

enableAutoUnmount(afterEach);

const getEnvironmentChangelogs = vi.fn();
vi.mock("@/api/generated", () => ({
  getEnvironmentChangelogs: (...args: unknown[]) => getEnvironmentChangelogs(...args),
  checkExtensionCompatibility: vi.fn(),
}));
vi.mock("vue-router", async () => {
  const { RouterLinkStub: stub } = await import("@vue/test-utils");
  return { RouterLink: stub, useRoute: () => ({ params: { environmentId: "7" } }) };
});

const environment = ref<Record<string, unknown> | null>(null);
const latestShopwareVersion = ref<string | null>(null);
vi.mock("@/composables/useEnvironmentDetail", () => ({
  useEnvironmentDetail: () => ({ environment, shopwareVersions: ref([]), latestShopwareVersion }),
}));

import DetailEnvironment from "./DetailEnvironment.vue";

const check = (id: string, level: string) => ({ id, level, message: `message ${id}` });

async function mountOverview(overrides: Record<string, unknown> = {}) {
  environment.value = {
    id: 7,
    shopwareVersion: "6.7.8.0",
    checks: [check("ok", "green")],
    ignores: [],
    extensions: [],
    scheduledTasks: [],
    openAccountFindings: 0,
    accountMonitoringState: "ok",
    environmentToken: "token",
    ...overrides,
  };
  const wrapper = mount(DetailEnvironment, {
    global: {
      stubs: {
        Tooltip: true,
        EnvironmentChangelog: true,
        ShopwareUpdateWizard: true,
      },
    },
  });
  await flushPromises();
  return wrapper;
}

const rows = (wrapper: Awaited<ReturnType<typeof mountOverview>>) =>
  wrapper
    .findAllComponents(RouterLinkStub)
    .filter((link) => link.find(".font-medium").exists())
    .map((link) => link.find(".font-medium").text());

describe("DetailEnvironment", () => {
  beforeEach(() => {
    latestShopwareVersion.value = null;
    getEnvironmentChangelogs.mockResolvedValue({ data: { entries: [] } });
  });

  it("lists problems of every section, most severe first", async () => {
    const wrapper = await mountOverview({
      checks: [check("a", "yellow"), check("b", "red"), check("c", "green")],
      openAccountFindings: 2,
      extensions: [{ label: "PayPal", installed: true, version: "1.0.0", latestVersion: "1.1.0" }],
    });
    expect(rows(wrapper)).toEqual([
      "message b",
      "message a",
      "2 account changes need review",
      "1 extension update available",
    ]);
    expect(wrapper.text()).toContain("4 open");
    expect(wrapper.text()).toContain("1 check passed");
  });

  // The API reports these as checks too.
  it("does not repeat overdue tasks and account findings as checks", async () => {
    const wrapper = await mountOverview({
      checks: [check("task.cleanup", "yellow"), check("account.user.1.new_admin_user", "red")],
      scheduledTasks: [{ id: "1", name: "cleanup", overdue: true, status: "scheduled" }],
      openAccountFindings: 1,
    });
    expect(rows(wrapper)).toEqual(["1 account change needs review", "1 scheduled task overdue"]);
  });

  it("leaves out ignored checks and inactive tasks", async () => {
    const wrapper = await mountOverview({
      checks: [check("a", "red"), check("task.cleanup", "yellow")],
      ignores: ["a", "task.cleanup"],
      scheduledTasks: [
        { id: "1", name: "cleanup", overdue: true, status: "scheduled" },
        { id: "2", name: "other", overdue: true, status: "inactive" },
      ],
    });
    expect(rows(wrapper)).toEqual([]);
  });

  it("shortens a long list of checks but counts all of them", async () => {
    const wrapper = await mountOverview({
      checks: Array.from({ length: 9 }, (_, index) => check(`c${index}`, "yellow")),
    });
    expect(rows(wrapper)).toHaveLength(7);
    expect(rows(wrapper).at(-1)).toBe("3 more checks");
    expect(wrapper.text()).toContain("9 open");
  });

  // Zero findings is only good news once somebody actually looked.
  it.each([
    ["pending", "Not initialised yet"],
    ["unsupported", "does not serve the account endpoint"],
    ["error", "last account check failed"],
  ])("reports account monitoring state %s next to open findings", async (state, expected) => {
    const wrapper = await mountOverview({ accountMonitoringState: state, openAccountFindings: 1 });
    expect(rows(wrapper)).toHaveLength(2);
    expect(rows(wrapper)[1]).toContain(expected);
  });

  it("says so when account monitoring is switched off", async () => {
    const wrapper = await mountOverview({ accountMonitoringState: "off" });
    expect(rows(wrapper)).toEqual([]);
    expect(wrapper.find("dl").text()).toMatch(/Account monitoring\s*Disabled/);
  });

  it("does not claim that checks passed when there are no results", async () => {
    const wrapper = await mountOverview({ checks: [] });
    expect(wrapper.text()).toContain("No check results yet");
    expect(wrapper.text()).not.toContain("passed");
  });

  it("offers the compatibility check only when an update exists", async () => {
    expect((await mountOverview()).text()).not.toContain("Compatibility Check");
    latestShopwareVersion.value = "6.7.9.0";
    const wrapper = await mountOverview();
    expect(wrapper.text()).toContain("Shopware 6.7.9.0 is available");
    expect(wrapper.text()).toContain("Compatibility Check");
  });
});
