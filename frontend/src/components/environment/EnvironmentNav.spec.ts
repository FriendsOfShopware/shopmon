import { beforeEach, describe, expect, it, vi } from "vitest";
import { mount, RouterLinkStub } from "@vue/test-utils";
import { reactive } from "vue";

import type { EnvironmentDetail } from "@/api/generated";

const route = reactive({
  name: "account.environments.detail",
  params: { environmentId: "7" },
});
vi.mock("vue-router", () => ({
  useRoute: () => route,
  useRouter: () => ({ push: vi.fn() }),
}));

import EnvironmentNav from "./EnvironmentNav.vue";

function mountNav(environment: Partial<EnvironmentDetail> = {}, props = {}) {
  return mount(EnvironmentNav, {
    props: {
      environment: {
        checks: [],
        ignores: [],
        extensions: [],
        scheduledTasks: [],
        openAccountFindings: 0,
        ...environment,
      } as unknown as EnvironmentDetail,
      showLogs: true,
      showSitespeed: true,
      ...props,
    },
    global: { stubs: { RouterLink: RouterLinkStub } },
  });
}

type Wrapper = ReturnType<typeof mountNav>;
const labels = (wrapper: Wrapper) => wrapper.findAll("nav a").map((link) => link.text());
const link = (wrapper: Wrapper, label: string) =>
  wrapper.findAll("nav a").find((entry) => entry.text().startsWith(label))!;

describe("EnvironmentNav", () => {
  beforeEach(() => {
    route.name = "account.environments.detail";
  });

  it("lists every section once, grouped", () => {
    const wrapper = mountNav();
    expect(labels(wrapper)).toEqual([
      "Overview",
      "Checks",
      "Uptime",
      "Status history",
      "Sitespeed",
      "Extensions",
      "Accounts",
      "Scheduled tasks",
      "Queue",
      "Logs",
      "Changelog",
      "Deployments",
    ]);
    expect(wrapper.find("nav").text()).toMatch(/Health.*System.*Changes/);
  });

  it("leaves out logs and sitespeed when they are not available", () => {
    const wrapper = mountNav({}, { showLogs: false, showSitespeed: false });
    expect(labels(wrapper)).not.toContain("Logs");
    expect(labels(wrapper)).not.toContain("Sitespeed");
  });

  it("counts open problems instead of entries", () => {
    const wrapper = mountNav({
      checks: [
        { id: "a", level: "red", message: "" },
        { id: "b", level: "yellow", message: "" },
        { id: "c", level: "green", message: "" },
      ],
      ignores: ["b"],
    });
    expect(link(wrapper, "Checks").text()).toBe("Checks1");
    expect(link(wrapper, "Checks").html()).toContain("text-destructive");
    expect(link(wrapper, "Extensions").text()).toBe("Extensions");
  });

  it("flags uptime while the shop is down", () => {
    expect(link(mountNav({ uptime: { status: "up" } as never }), "Uptime").text()).toBe("Uptime");
    const down = link(mountNav({ uptime: { status: "down" } as never }), "Uptime");
    expect(down.text()).toBe("Uptime1");
    expect(down.html()).toContain("text-destructive");
  });

  it("marks deployments as current on a single deployment", () => {
    route.name = "account.environments.detail.deployment";
    const wrapper = mountNav();
    expect(link(wrapper, "Deployments").attributes("aria-current")).toBe("page");
    expect(link(wrapper, "Overview").attributes("aria-current")).toBeUndefined();
  });
});
