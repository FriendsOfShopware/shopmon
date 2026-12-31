import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { reactive } from "vue";

enableAutoUnmount(afterEach);

const getEnvironmentLogFiles = vi.fn();
const getEnvironmentLogEntries = vi.fn();
vi.mock("@/api/generated", () => ({
  getEnvironmentLogFiles: (...args: unknown[]) => getEnvironmentLogFiles(...args),
  getEnvironmentLogEntries: (...args: unknown[]) => getEnvironmentLogEntries(...args),
}));

const routeParams = reactive({ environmentId: "7" });
vi.mock("vue-router", () => ({ useRoute: () => ({ params: routeParams }) }));
vi.mock("@/composables/useAlert", () => ({
  useAlert: () => ({ success: vi.fn(), error: vi.fn() }),
}));

import FilterSelect from "@/components/FilterSelect.vue";
import DetailLogs from "./DetailLogs.vue";

// FilterSelect is generic, which test-utils can't type.
interface LevelSelect {
  $props: { id: string; options: { value: string }[] };
  $emit: (event: string, value: string) => void;
}

function files(overrides: Record<string, unknown> = {}) {
  return {
    data: { status: "available", files: ["prod.log"], missingPrivileges: [], ...overrides },
  };
}

function entry(message: string, level = "ERROR", second = 0) {
  return {
    date: `2026-12-31T10:00:0${second}+00:00`,
    channel: "app",
    level,
    message,
    truncated: false,
  };
}

function page(entries: unknown[], hasMore = false) {
  return { data: { entries, hasMore, nextOffset: entries.length } };
}

async function mountView() {
  const wrapper = mount(DetailLogs);
  await flushPromises();
  return wrapper;
}

function button(wrapper: Awaited<ReturnType<typeof mountView>>, text: string) {
  return wrapper.findAll("button").find((b) => b.text().includes(text));
}

describe("DetailLogs", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    routeParams.environmentId = "7";
    getEnvironmentLogFiles.mockResolvedValue(files());
    getEnvironmentLogEntries.mockResolvedValue(page([entry("Payment failed")]));
  });

  it("opens the newest file and shows an entry's trace on click", async () => {
    getEnvironmentLogEntries.mockResolvedValue(
      page([{ message: "#0 Kernel.php", truncated: false }, entry("Payment failed")]),
    );
    const wrapper = await mountView();

    expect(getEnvironmentLogEntries).toHaveBeenCalledWith({
      path: { environmentId: 7 },
      query: { file: "prod.log", offset: 0, limit: 100 },
    });
    expect(wrapper.text()).not.toContain("#0 Kernel.php");
    await button(wrapper, "Payment failed")?.trigger("click");
    expect(wrapper.text()).toContain("#0 Kernel.php");
  });

  it("filters by level", async () => {
    getEnvironmentLogEntries.mockResolvedValue(
      page([entry("Payment failed"), entry("Slow query", "WARNING")]),
    );
    const wrapper = await mountView();
    const level = wrapper
      .findAllComponents(FilterSelect)
      .map((select) => select.vm as unknown as LevelSelect)
      .find((select) => select.$props.id === "log-level");
    expect(level?.$props.options.map((option) => option.value)).toEqual([
      "all",
      "errors",
      "EMERGENCY",
      "ALERT",
      "CRITICAL",
      "ERROR",
      "WARNING",
      "NOTICE",
      "INFO",
      "DEBUG",
    ]);
    level?.$emit("update:modelValue", "WARNING");
    await flushPromises();
    expect(wrapper.text()).toContain("Slow query");
    expect(wrapper.text()).not.toContain("Payment failed");
  });

  it("loads older lines after the current ones", async () => {
    getEnvironmentLogEntries
      .mockResolvedValueOnce(page([entry("newer", "ERROR", 2)], true))
      .mockResolvedValueOnce(page([entry("older", "ERROR", 1)]));
    const wrapper = await mountView();
    await button(wrapper, "Load older lines")?.trigger("click");
    await flushPromises();

    expect(getEnvironmentLogEntries.mock.calls[1][0].query.offset).toBe(1);
    expect(wrapper.text()).toMatch(/newer[\s\S]*older/);
    expect(button(wrapper, "Load older lines")).toBeUndefined();
  });

  it("names the missing permission", async () => {
    getEnvironmentLogFiles.mockResolvedValue(
      files({
        status: "missing_privilege",
        files: [],
        missingPrivileges: ["frosh_tools_logs:read"],
      }),
    );
    const wrapper = await mountView();
    expect(wrapper.text()).toContain("frosh_tools_logs:read");
    expect(getEnvironmentLogEntries).not.toHaveBeenCalled();
  });

  it("tells members who can read logs", async () => {
    getEnvironmentLogFiles.mockResolvedValue({
      error: { message: "forbidden" },
      response: { status: 403 },
    });
    const wrapper = await mountView();
    expect(wrapper.text()).toContain("Only owners and admins can read logs");
  });

  it("drops a response for the environment that was left", async () => {
    let resolveFirst: (value: unknown) => void = () => {};
    getEnvironmentLogEntries
      .mockReturnValueOnce(new Promise((resolve) => (resolveFirst = resolve)))
      .mockResolvedValueOnce(page([entry("second shop")]));
    const wrapper = await mountView();
    routeParams.environmentId = "8";
    await flushPromises();
    resolveFirst(page([entry("first shop")]));
    await flushPromises();
    expect(wrapper.text()).toContain("second shop");
    expect(wrapper.text()).not.toContain("first shop");
  });
});
