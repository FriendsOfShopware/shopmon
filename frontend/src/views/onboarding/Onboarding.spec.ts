import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { reactive, ref } from "vue";
import Onboarding from "./Onboarding.vue";
import {
  createOrganization,
  createShop,
  getEnvironment,
  refreshEnvironment,
  subscribeToEnvironment,
} from "@/api/generated";
import { useAlert } from "@/composables/useAlert";
import { useOnboarding } from "@/composables/useOnboarding";

const route = reactive<{ query: Record<string, string> }>({ query: {} });
const navigate = vi.fn((to: { query?: Record<string, string> }) => {
  route.query = Object.fromEntries(
    Object.entries(to.query ?? {}).map(([key, value]) => [key, String(value)]),
  );
  return Promise.resolve();
});
vi.mock("vue-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue-router")>()),
  useRoute: () => route,
  useRouter: () => ({ push: navigate, replace: navigate }),
}));

vi.mock("@/api/generated", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/generated")>()),
  createOrganization: vi.fn(),
  createShop: vi.fn(),
  getEnvironment: vi.fn(),
  refreshEnvironment: vi.fn(),
  subscribeToEnvironment: vi.fn(),
}));

const activeOrganizationId = ref<string | null>(null);
vi.mock("@/composables/useSession", () => ({
  useSession: () => ({
    activeOrganizationId,
    session: ref({ user: { email: "me@example.com" } }),
  }),
  fetchSession: vi.fn(() => {
    activeOrganizationId.value = "org-1";
    return Promise.resolve(null);
  }),
}));
vi.mock("@/composables/useAccountShops", () => ({ fetchAccountShops: vi.fn() }));
vi.mock("@/composables/useAccountEnvironments", () => ({ fetchAccountEnvironments: vi.fn() }));

const answer = (data: unknown, error?: unknown, status = error ? 400 : 200) =>
  ({ data, error, response: new Response(null, { status }) }) as never;
const environment = (fields = {}) =>
  answer({
    id: 7,
    shopwareVersion: "6.7.8.0",
    lastScrapedAt: null,
    lastScrapedError: null,
    extensions: [],
    checks: [],
    ignores: [],
    subscribed: false,
    ...fields,
  });
const code = btoa(
  JSON.stringify({ url: "https://www.acme.example", clientId: "id", clientSecret: "secret" }),
);

describe("Onboarding", () => {
  let wrapper: VueWrapper;
  const open = async (query: Record<string, string> = {}) => {
    route.query = query;
    wrapper = mount(Onboarding);
    await flushPromises();
  };
  const click = async (label: string) => {
    await wrapper
      .findAll("button")
      .find((button) => button.text() === label)!
      .trigger("click");
    await flushPromises();
  };

  beforeEach(() => {
    vi.clearAllMocks();
    vi.useFakeTimers();
    localStorage.clear();
    useOnboarding().forget();
    activeOrganizationId.value = "org-1";
    vi.mocked(getEnvironment).mockResolvedValue(environment());
  });
  afterEach(() => {
    wrapper.unmount();
    vi.useRealTimers();
  });

  it("goes from creating an organization to connecting a shop", async () => {
    activeOrganizationId.value = null;
    vi.mocked(createOrganization).mockResolvedValue(answer({}));
    await open();
    expect(wrapper.text()).toContain("Create your organization");

    await wrapper.find("#organization-name").setValue(" Acme ");
    await wrapper.find("form").trigger("submit");
    await flushPromises();

    expect(createOrganization).toHaveBeenCalledWith({ body: { name: "Acme" } });
    expect(wrapper.text()).toContain("Connect your first shop");
  });

  it("connects with a setup code and remembers the unfinished guide", async () => {
    vi.mocked(createShop).mockResolvedValue(answer({ name: "acme", defaultEnvironmentId: 7 }));
    await open();
    expect(wrapper.find("#shop-name").exists()).toBe(false);

    await wrapper.find("#setup-code").setValue(code);
    expect((wrapper.find("#shop-name").element as HTMLInputElement).value).toBe("acme.example");
    await wrapper.find("form").trigger("submit");
    await flushPromises();

    expect(createShop).toHaveBeenCalledWith({
      path: { orgId: "org-1" },
      body: {
        name: "acme.example",
        environmentName: "Production",
        environmentUrl: "https://www.acme.example",
        clientId: "id",
        clientSecret: "secret",
      },
    });
    expect(route.query.environment).toBe("7");
    expect(useOnboarding().unfinished.value?.environmentId).toBe(7);
  });

  it("rejects a broken code and explains a refused connection", async () => {
    vi.mocked(createShop).mockResolvedValue(answer(undefined, { message: "Keys rejected" }));
    await open();
    await wrapper.find("#setup-code").setValue("nonsense");
    expect(wrapper.text()).toContain("This is not a complete setup code");
    expect(wrapper.find("button[type=submit]").attributes("disabled")).toBeDefined();

    await wrapper.find("#setup-code").setValue(code);
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(wrapper.text()).toContain("Keys rejected");
    expect(wrapper.text()).toContain("Nothing was saved");
  });

  it("does not claim that nothing was saved when the answer got lost", async () => {
    vi.mocked(createShop).mockRejectedValue(new TypeError("Failed to fetch"));
    await open();
    await wrapper.find("#setup-code").setValue(code);
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(wrapper.text()).toContain("the shop may have been saved");
    expect(wrapper.text()).not.toContain("Nothing was saved");
  });

  it("remembers the shop when somebody leaves while it is connecting", async () => {
    let finish: (result: never) => void = () => {};
    vi.mocked(createShop).mockReturnValue(new Promise((resolve) => (finish = resolve)) as never);
    await open();
    await wrapper.find("#setup-code").setValue(code);
    await wrapper.find("form").trigger("submit");
    wrapper.unmount();
    finish(answer({ name: "acme", defaultEnvironmentId: 7 }));
    await flushPromises();
    expect(useOnboarding().unfinished.value?.environmentId).toBe(7);
    expect(navigate).not.toHaveBeenCalled();
  });

  it("stops asking for a shop that is gone", async () => {
    vi.mocked(getEnvironment).mockResolvedValue(answer(undefined, { message: "gone" }, 404));
    await open({ environment: "7" });
    expect(wrapper.text()).toContain("This shop is not available");
    await vi.advanceTimersByTimeAsync(60_000);
    expect(getEnvironment).toHaveBeenCalledTimes(1);
  });

  it("waits for the first check and lists what it found", async () => {
    await open({ environment: "7" });
    expect(wrapper.text()).toContain("Checking your shop for the first time");

    vi.mocked(getEnvironment).mockResolvedValue(
      environment({
        lastScrapedAt: "2027-01-01T10:00:00Z",
        checks: [
          { id: "a", level: "green", message: "Fine" },
          { id: "b", level: "yellow", message: "Admin worker is enabled" },
        ],
      }),
    );
    await vi.advanceTimersByTimeAsync(2000);
    expect(wrapper.text()).toContain("Your shop has 1 thing to look at");
    expect(wrapper.text()).toContain("Admin worker is enabled");

    // Nothing keeps asking once the result is in.
    const calls = vi.mocked(getEnvironment).mock.calls.length;
    await vi.advanceTimersByTimeAsync(60_000);
    expect(getEnvironment).toHaveBeenCalledTimes(calls);
  });

  it("does not play down red findings", async () => {
    vi.mocked(getEnvironment).mockResolvedValue(
      environment({
        lastScrapedAt: "2027-01-01T10:00:00Z",
        checks: [{ id: "a", level: "red", message: "Known security issue" }],
      }),
    );
    await open({ environment: "7" });
    expect(wrapper.text()).toContain("Start with the red ones");
    expect(wrapper.text()).not.toContain("Nothing has to be fixed right now");
  });

  it("shows why the first check failed and waits for a newer result after a retry", async () => {
    const failed = { lastScrapedAt: "2027-01-01T10:00:00Z", lastScrapedError: "Timed out" };
    vi.mocked(getEnvironment).mockResolvedValue(environment(failed));
    vi.mocked(refreshEnvironment).mockResolvedValue(answer(undefined));
    await open({ environment: "7" });
    expect(wrapper.text()).toContain("Timed out");

    await click("Try again");
    expect(wrapper.text()).toContain("Checking your shop for the first time");

    vi.mocked(getEnvironment).mockResolvedValue(
      environment({ lastScrapedAt: "2027-01-01T10:01:00Z" }),
    );
    await vi.advanceTimersByTimeAsync(2000);
    expect(wrapper.text()).toContain("Your shop looks healthy");
  });

  it("turns on alerts only when asked, and then finishes", async () => {
    useOnboarding().remember({ organizationId: "org-1", environmentId: 7, name: "acme" });
    vi.mocked(subscribeToEnvironment).mockResolvedValue(answer(undefined));
    await open({ environment: "7", step: "alerts" });
    expect(subscribeToEnvironment).not.toHaveBeenCalled();

    await click("Turn on alerts");
    expect(wrapper.text()).toContain("You get them by email at me@example.com");
    await click("Open my shop");

    expect(useOnboarding().unfinished.value).toBeNull();
    expect(navigate).toHaveBeenLastCalledWith({
      name: "account.environments.detail",
      params: { environmentId: 7 },
    });
  });

  it("says so when it cannot tell whether alerts are on", async () => {
    vi.mocked(getEnvironment).mockRejectedValue(new TypeError("offline"));
    await open({ environment: "7", step: "alerts" });
    expect(useAlert().alert.value?.message).toContain("Check your connection");
    expect(wrapper.text()).toContain("Turn on alerts");
  });
});
