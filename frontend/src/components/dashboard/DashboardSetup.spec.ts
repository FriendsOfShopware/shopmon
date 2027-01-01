import { beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { ref } from "vue";
import DashboardSetup from "./DashboardSetup.vue";
import { useOnboarding } from "@/composables/useOnboarding";

const environments = ref<{ id: number }[]>([]);
vi.mock("@/composables/useAccountEnvironments", () => ({
  useAccountEnvironments: () => ({ environments }),
}));
vi.mock("@/composables/useSession", () => ({
  useSession: () => ({ activeOrganizationId: ref("org-1") }),
}));

const render = () => mount(DashboardSetup, { props: { empty: false } });

describe("DashboardSetup", () => {
  beforeEach(() => {
    environments.value = [{ id: 7 }];
    useOnboarding().remember({ organizationId: "org-1", environmentId: 7, name: "acme" });
  });

  it("offers to continue an unfinished setup until it is dismissed", async () => {
    const wrapper = render();
    expect(wrapper.text()).toContain("acme is connected");
    await wrapper.find("button").trigger("click");
    expect(wrapper.text()).toBe("");
  });

  it("offers nothing once the environment is deleted", () => {
    environments.value = [{ id: 8 }];
    expect(render().text()).toBe("");
  });
});
