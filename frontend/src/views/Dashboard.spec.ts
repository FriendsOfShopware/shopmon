import { describe, it, expect, vi, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { defineComponent, h, reactive, ref } from "vue";
import Dashboard from "./Dashboard.vue";

// Stubs
const StatusIconStub = defineComponent({
  name: "StatusIcon",
  props: ["status"],
  template: '<span :class="status">Status</span>',
});

const RouterLinkStub = defineComponent({
  name: "RouterLink",
  props: ["to"],
  setup(props, { slots }) {
    return () => h("a", { href: JSON.stringify(props.to) }, slots.default?.());
  },
});

// Mock data — shops now drive the dashboard; environments provide details
const mockShops = [
  {
    id: 1,
    name: "Test Shop 1",
    description: null,
    gitUrl: null,
    organizationId: "org-1",
    organizationName: "Test Org",
    defaultEnvironmentId: 1,
  },
  {
    id: 2,
    name: "Test Shop 2",
    description: null,
    gitUrl: null,
    organizationId: "org-1",
    organizationName: "Test Org",
    defaultEnvironmentId: 2,
  },
];

const mockEnvironments = [
  {
    id: 1,
    name: "Test Environment 1",
    url: "https://shop1.example.com",
    organizationId: "org-1",
    organizationName: "Test Org",
    shopId: 1,
    shopName: "Test Shop 1",
    shopwareVersion: "6.5.0",
    status: "green",
    favicon: null,
    lastScrapedAt: null,
    lastScrapedError: null,
  },
  {
    id: 2,
    name: "Test Environment 2",
    url: "https://shop2.example.com",
    organizationId: "org-1",
    organizationName: "Test Org",
    shopId: 2,
    shopName: "Test Shop 2",
    shopwareVersion: "6.4.0",
    status: "red",
    favicon: "/favicon.ico",
    lastScrapedAt: null,
    lastScrapedError: null,
  },
];

const mockChangelogs = [
  {
    id: 1,
    environmentId: 1,
    environmentName: "Test Environment 1",
    environmentShopName: "Test Shop 1",
    environmentOrganizationName: "Test Org",
    environmentOrganizationId: "org-1",
    extensions: [
      {
        name: "Test Extension",
        label: "Test Extension",
        state: "installed",
        oldVersion: "1.0.0",
        newVersion: "1.1.0",
        active: true,
      },
    ],
    oldShopwareVersion: null,
    newShopwareVersion: null,
    date: new Date("2024-01-15").toISOString(),
  },
];

const mockDashboard = {
  attention: [
    {
      kind: "check",
      checkId: "admin.worker",
      level: "red",
      message: "Admin worker",
      messageKey: null,
      params: {},
      environmentIds: [1, 2],
    },
    {
      kind: "tasks",
      checkId: "",
      level: "yellow",
      message: "",
      messageKey: null,
      params: {},
      environmentIds: [2],
    },
  ],
  attentionTotal: 12,
  advisories: [
    {
      id: "CVE-2026-1",
      title: "Stored XSS",
      cve: "CVE-2026-1",
      severity: "high",
      environmentIds: [1],
    },
  ],
  advisoriesTotal: 1,
  extensionUpdates: 3,
  statusHistory: [
    { date: "2026-12-30", green: 2, yellow: 0, red: 0 },
    { date: "2026-12-31", green: 1, yellow: 0, red: 1 },
  ],
};

vi.mock("@/api/generated", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/generated")>()),
  getAccountChangelogs: vi.fn(),
  getAccountDashboard: vi.fn(),
  getAccountShops: vi.fn(),
  listDashboards: vi.fn(),
  createDashboard: vi.fn(),
  updateDashboard: vi.fn(),
  deleteDashboard: vi.fn(),
}));

const mockRoute = reactive({
  name: "account.dashboard",
  query: {} as Record<string, string>,
});
const navigate = vi.fn(async (to: { query: Record<string, string> }) => {
  mockRoute.query = to.query;
});
vi.mock("vue-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue-router")>()),
  useRoute: () => mockRoute,
  useRouter: () => ({ push: navigate, replace: navigate }),
}));

// Mock changelog helper
vi.mock("@/helpers/changelogSummary", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/helpers/changelogSummary")>()),
  sumChanges: (row: any) => row.extensions?.length ?? 0,
}));

// Mock formatter
vi.mock("@/helpers/formatter", () => ({
  formatDate: (date: string) => new Date(date).toLocaleDateString(),
}));

// Mock useAccountEnvironments - note: vi.mock is hoisted, so we use dynamic ref
const mockEnvironmentsRef = ref([] as any[]);
vi.mock("@/composables/useAccountEnvironments", () => ({
  useAccountEnvironments: () => ({
    environments: mockEnvironmentsRef,
  }),
  fetchAccountEnvironments: vi.fn(),
}));

// Mock useSession — keep activeOrganizationId as a shared ref so tests can
// simulate org switches (which should clear the dashboard status filter).
const mockActiveOrganizationId = ref<string | null>(null);
vi.mock("@/composables/useSession", () => ({
  useSession: () => ({
    session: ref({ user: { id: "1" } }),
    activeOrganizationId: mockActiveOrganizationId,
  }),
}));

import {
  createDashboard,
  deleteDashboard,
  getAccountChangelogs,
  getAccountDashboard,
  getAccountShops,
  listDashboards,
  updateDashboard,
} from "@/api/generated";
import { defaultDashboard } from "@/helpers/dashboard";

const customer = {
  id: "customer",
  name: "Customer",
  allShops: false,
  shopIds: [2],
  widgets: [
    { type: "shops", width: "full" },
    { type: "status", width: "half" },
  ],
};

function answer(data?: unknown, error?: unknown) {
  return { data, error, response: new Response() } as any;
}

function mockDashboards(canManage: boolean, ...custom: unknown[]) {
  vi.mocked(listDashboards).mockResolvedValue(
    answer({ canManage, dashboards: [defaultDashboard(), ...custom] }),
  );
}

describe("Dashboard", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    mockRoute.query = {};
    mockDashboards(false);
    mockActiveOrganizationId.value = null;
    // Populate the environments ref for useAccountEnvironments mock
    mockEnvironmentsRef.value = mockEnvironments;
    // Reset mock data
    vi.mocked(getAccountShops).mockResolvedValue({
      data: mockShops,
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(getAccountChangelogs).mockResolvedValue({
      data: mockChangelogs,
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(getAccountDashboard).mockResolvedValue({
      data: mockDashboard,
      error: undefined,
      response: new Response(),
    } as any);
  });

  function mountComponent() {
    return mount(Dashboard, {
      global: {
        stubs: {
          StatusIcon: StatusIconStub,
          RouterLink: RouterLinkStub,
        },
      },
    });
  }

  it("renders successfully", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.exists()).toBe(true);
  });

  it("displays dashboard title", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.find("h1").text()).toBe("Dashboard");
  });

  it("displays My Environments section", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("My Environments");
  });

  it("displays environments data", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("Test Shop 1");
    expect(wrapper.text()).toContain("Test Shop 2");
    expect(wrapper.text()).toContain("6.5.0");
  });

  it("displays environment status icons", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    const statusIcons = wrapper.findAllComponents(StatusIconStub);
    // Two shop cards and two open problems.
    expect(statusIcons.length).toBe(4);
  });

  it("displays Shopware Versions section", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("Shopware Versions");
  });

  it("displays version distribution data", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("6.5.0");
    expect(wrapper.text()).toContain("6.4.0");
  });

  it("displays Last Changes section when changelogs exist", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("Last Changes");
  });

  it("does not display Last Changes section when no changelogs", async () => {
    vi.mocked(getAccountChangelogs).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("No recent changes");
  });

  it("displays changelog data", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("Test Shop 1 · Test Environment 1");
  });

  it("displays correct environment links", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    const links = wrapper.findAll("a");
    const shopLink = links.find((l) => l.text().includes("Test Shop 1"));
    expect(shopLink).toBeTruthy();
  });

  it("shows open problems and expands the affected shops", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("12 open");
    expect(wrapper.text()).toContain("3 extension updates available");

    const problem = wrapper.findAll("button").find((b) => b.text().includes("Admin worker"))!;
    expect(problem.text()).toContain("2 shops");
    await problem.trigger("click");
    const links = wrapper.findAll("li a").map((a) => a.attributes("href"));
    expect(links.filter((href) => href?.includes("detail.checks"))).toHaveLength(2);

    // A problem in a single shop links straight to it.
    const tasks = wrapper.findAll("li a").find((a) => a.text().includes("tasks are overdue"))!;
    expect(tasks.text()).toContain("Test Shop 2");
    expect(tasks.attributes("href")).toContain("detail.tasks");
  });

  it("lists security advisories and the status history", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    const advisory = wrapper.findAll("a").find((a) => a.text().includes("Stored XSS"))!;
    expect(advisory.attributes("href")).toContain("CVE-2026-1");
    expect(wrapper.findAll("table tbody tr")).toHaveLength(2);
  });

  it("offers a retry when the widgets cannot be loaded", async () => {
    vi.mocked(getAccountDashboard).mockResolvedValueOnce({
      data: undefined,
      error: { message: "failed" },
      response: new Response(),
    } as any);
    localStorage.clear();
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("could not be loaded");
    expect(wrapper.text()).toContain("Test Shop 1");

    const retry = wrapper.findAll("button").find((b) => b.text() === "Try again")!;
    await retry.trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("Admin worker");
  });

  it("clears the status filter when the active organization changes", async () => {
    const wrapper = mountComponent();
    await flushPromises();

    const errorFilter = () =>
      wrapper
        .findAll("button")
        .find((b) => b.text().includes("Errors") && b.attributes("aria-pressed") !== undefined)!;
    await errorFilter().trigger("click");
    await flushPromises();
    expect(errorFilter().attributes("aria-pressed")).toBe("true");
    const shopGrid = () => wrapper.find("section");
    expect(shopGrid().text()).not.toContain("Test Shop 1");
    expect(shopGrid().text()).toContain("Test Shop 2");

    mockActiveOrganizationId.value = "org-2";
    await flushPromises();
    expect(errorFilter().attributes("aria-pressed")).toBe("false");
    expect(shopGrid().text()).toContain("Test Shop 1");
    expect(shopGrid().text()).toContain("Test Shop 2");
  });

  it("ignores stale dashboard responses after an organization switch", async () => {
    type Deferred<T> = {
      promise: Promise<T>;
      resolve: (value: T) => void;
    };
    function deferred<T>(): Deferred<T> {
      let resolve!: (value: T) => void;
      const promise = new Promise<T>((r) => {
        resolve = r;
      });
      return { promise, resolve };
    }

    const firstShops = deferred<any>();
    const secondShops = deferred<any>();
    let callCount = 0;
    vi.mocked(getAccountShops).mockImplementation(() => {
      callCount++;
      if (callCount === 1) return firstShops.promise;
      return secondShops.promise;
    });

    const wrapper = mountComponent();
    mockActiveOrganizationId.value = "org-2";
    await flushPromises();

    const laterOrgShops = [
      {
        id: 99,
        name: "Later Org Shop",
        description: null,
        gitUrl: null,
        organizationId: "org-2",
        organizationName: "Org 2",
        defaultEnvironmentId: null,
      },
    ];
    const earlierOrgShops = [
      {
        id: 1,
        name: "Stale Org Shop",
        description: null,
        gitUrl: null,
        organizationId: "org-1",
        organizationName: "Org 1",
        defaultEnvironmentId: null,
      },
    ];

    secondShops.resolve({ data: laterOrgShops, error: undefined, response: new Response() });
    await flushPromises();
    expect(wrapper.text()).toContain("Later Org Shop");

    firstShops.resolve({ data: earlierOrgShops, error: undefined, response: new Response() });
    await flushPromises();
    expect(wrapper.text()).toContain("Later Org Shop");
    expect(wrapper.text()).not.toContain("Stale Org Shop");
  });

  function button(wrapper: ReturnType<typeof mountComponent>, label: string) {
    return wrapper
      .findAll("button")
      .find((b) => b.text() === label || b.attributes("aria-label") === label);
  }

  it("shows only the shops and widgets of the dashboard in the address", async () => {
    mockActiveOrganizationId.value = "org-1";
    mockRoute.query = { dashboard: "customer" };
    mockDashboards(false, customer);
    const wrapper = mountComponent();
    await flushPromises();

    expect(vi.mocked(getAccountDashboard)).toHaveBeenCalledWith({
      query: { dashboardId: "customer" },
    });
    expect(wrapper.text()).toContain("Test Shop 2");
    expect(wrapper.text()).not.toContain("Test Shop 1");
    expect(wrapper.text()).not.toContain("Needs attention");
    // Members can look but not change anything.
    expect(button(wrapper, "Customize")).toBeUndefined();
    expect(wrapper.text()).not.toContain("New dashboard");
  });

  it("falls back to the default dashboard when the one in the address is gone", async () => {
    mockActiveOrganizationId.value = "org-1";
    mockRoute.query = { dashboard: "deleted" };
    const wrapper = mountComponent();
    await flushPromises();
    expect(mockRoute.query).toEqual({});
    expect(vi.mocked(getAccountDashboard)).toHaveBeenLastCalledWith({ query: undefined });
    expect(wrapper.text()).toContain("Test Shop 1");
  });

  it("previews layout changes and drops them on cancel", async () => {
    mockActiveOrganizationId.value = "org-1";
    mockDashboards(true);
    const wrapper = mountComponent();
    await flushPromises();
    await button(wrapper, "Customize")!.trigger("click");
    // The default dashboard has no name and always all shops.
    expect(wrapper.find("form input").exists()).toBe(false);

    await button(wrapper, "Remove Needs attention")!.trigger("click");
    expect(wrapper.text()).not.toContain("Admin worker");
    await button(wrapper, "Cancel")!.trigger("click");
    expect(wrapper.text()).toContain("Admin worker");

    await button(wrapper, "Customize")!.trigger("click");
    await button(wrapper, "Move Shop status down")!.trigger("click");
    vi.mocked(updateDashboard).mockResolvedValue(answer());
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    const call = vi.mocked(updateDashboard).mock.calls[0][0];
    expect(call.path).toEqual({ orgId: "org-1", dashboardId: "default" });
    expect(call.body.widgets.slice(0, 2).map((widget) => widget.type)).toEqual([
      "extensionUpdates",
      "status",
    ]);
    expect(wrapper.find("form").exists()).toBe(false);
  });

  it("creates a dashboard for chosen shops and opens it", async () => {
    mockActiveOrganizationId.value = "org-1";
    mockDashboards(true);
    const wrapper = mountComponent();
    await flushPromises();
    await button(wrapper, "+ New dashboard")!.trigger("click");
    await wrapper.find("form input[maxlength]").setValue("Customer");
    await wrapper.findAll("form input[type=radio]")[1].setValue();
    expect(button(wrapper, "Save")!.attributes("disabled")).toBeDefined();
    await wrapper.findAll("form input[type=checkbox]")[1].setValue(true);

    vi.mocked(createDashboard).mockResolvedValueOnce(answer(undefined, { message: "Nope" }));
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(wrapper.find("form").text()).toContain("Nope");

    vi.mocked(createDashboard).mockResolvedValueOnce(answer({ id: "customer" }));
    mockDashboards(true, customer);
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(vi.mocked(createDashboard).mock.lastCall![0].body).toMatchObject({
      name: "Customer",
      allShops: false,
      shopIds: [2],
    });
    expect(mockRoute.query).toEqual({ dashboard: "customer" });
    expect(wrapper.find("[aria-current=page]").text()).toBe("Customer");
    expect(wrapper.text()).not.toContain("Test Shop 1");
    expect(vi.mocked(deleteDashboard)).not.toHaveBeenCalled();
  });
});
