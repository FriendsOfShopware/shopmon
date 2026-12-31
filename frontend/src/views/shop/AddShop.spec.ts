import { describe, it, expect, vi, beforeAll, afterAll } from "vitest";
import { ref } from "vue";
import { mount, flushPromises, type VueWrapper } from "@vue/test-utils";
import AddShop from "./AddShop.vue";

const mockOrganizations = [
  { id: "org-1", name: "Organization A" },
  { id: "org-2", name: "Organization B" },
];

const mockPush = vi.fn();
vi.mock("vue-router", () => ({
  useRouter: () => ({ push: mockPush }),
  useRoute: () => ({ query: {} }),
  RouterLink: {
    name: "RouterLink",
    props: ["to"],
    template: "<a><slot /></a>",
  },
}));

vi.mock("@/api/generated", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/generated")>()),
  getAccountOrganizations: vi.fn(),
  createShop: vi.fn(),
}));

vi.mock("@/composables/useAlert", () => ({
  useAlert: () => ({
    error: vi.fn(),
    success: vi.fn(),
  }),
}));

vi.mock("@/composables/useAccountShops", () => ({
  fetchAccountShops: vi.fn(() => Promise.resolve([])),
}));

vi.mock("@/composables/useAccountEnvironments", () => ({
  fetchAccountEnvironments: vi.fn(() => Promise.resolve([])),
}));

const activeOrganizationId = ref<string | null>("org-2");
vi.mock("@/composables/useSession", () => ({
  useSession: () => ({ activeOrganizationId }),
}));

import { createShop, getAccountOrganizations } from "@/api/generated";

describe("AddShop", () => {
  let wrapper: VueWrapper;

  beforeAll(async () => {
    vi.clearAllMocks();
    vi.mocked(getAccountOrganizations).mockResolvedValue({
      data: mockOrganizations,
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(createShop).mockResolvedValue({
      data: {},
      error: undefined,
      response: new Response(),
    } as any);
    wrapper = mount(AddShop);
    await flushPromises();
  });

  afterAll(() => {
    wrapper.unmount();
  });

  it("renders page title", () => {
    expect(wrapper.find("h1").text()).toBe("New Shop");
  });

  it("renders form when organizations are loaded", () => {
    expect(wrapper.find("form").exists()).toBe(true);
  });

  it("displays Shop Information section", () => {
    expect(wrapper.text()).toContain("Shop Information");
  });

  it("has name input field", () => {
    expect(wrapper.find('input[name="name"]').exists()).toBe(true);
  });

  it("has description textarea", () => {
    expect(wrapper.find('textarea[name="description"]').exists()).toBe(true);
  });

  it("has git URL input field", () => {
    expect(wrapper.find('input[name="gitUrl"]').exists()).toBe(true);
  });

  it("does not ask for the organization when one is active", () => {
    expect(wrapper.text()).not.toContain("Organization");
  });

  it("creates the shop in the active organization", async () => {
    await wrapper.find('input[name="name"]').setValue("My Shop");
    await wrapper.find('input[name="environmentName"]').setValue("Production");
    await wrapper.find('input[name="environmentUrl"]').setValue("https://shop.example.com/");
    await wrapper.find('input[name="clientId"]').setValue("client");
    await wrapper.find('input[name="clientSecret"]').setValue("secret");
    await wrapper.find("form").trigger("submit");

    // Validation runs asynchronously before the submit handler.
    await vi.waitFor(() =>
      expect(createShop).toHaveBeenCalledWith(
        expect.objectContaining({ path: { orgId: "org-2" } }),
      ),
    );
  });

  it("has save button", () => {
    const btn = wrapper.find('button[type="submit"]');
    expect(btn.exists()).toBe(true);
    expect(btn.text()).toContain("Create Shop");
  });
});

describe("AddShop without an active organization", () => {
  it("falls back to the organization select", async () => {
    activeOrganizationId.value = null;
    vi.mocked(getAccountOrganizations).mockResolvedValue({
      data: mockOrganizations,
      error: undefined,
      response: new Response(),
    } as any);
    const wrapper = mount(AddShop);
    await flushPromises();

    expect(wrapper.text()).toContain("Organization");
    wrapper.unmount();
    activeOrganizationId.value = "org-2";
  });
});
