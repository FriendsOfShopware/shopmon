import { describe, it, expect, vi, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { defineComponent, h, reactive, ref } from "vue";
import type { DashboardTask } from "@/api/generated";
import en from "@/locales/en.json";
import de from "@/locales/de.json";
import checkActions from "../../../api/internal/readmodel/account/dashboard_checks.go?raw";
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

function found(environmentId: number, name = "", current = "", recommended = "") {
  return { environmentId, name, current, recommended };
}

function task(overrides: Partial<DashboardTask>): DashboardTask {
  return {
    kind: "check",
    urgency: "today",
    subject: "",
    targetVersion: null,
    advisories: [],
    details: [found(1), found(2)],
    action: "",
    since: null,
    checkId: "",
    message: "",
    messageKey: null,
    params: {},
    ...overrides,
  };
}

const mockDashboard = {
  tasks: [
    task({
      kind: "shopwareUpdate",
      subject: "6.7",
      targetVersion: "6.7.10.1",
      advisories: [
        { id: "CVE-2026-1", title: "Stored XSS", severity: "high" },
        { id: "CVE-2026-2", title: "Open redirect", severity: "low" },
      ],
    }),
    task({ checkId: "custom", message: "Custom check failed" }),
    task({
      urgency: "soon",
      action: "adminWorker",
      details: [found(1, "", "enabled", "disabled")],
    }),
    task({
      urgency: "soon",
      kind: "shopwareUpdate",
      subject: "6.5",
      details: [found(2, "", "6.5.1.0")],
    }),
    task({
      urgency: "soon",
      kind: "packageUpdate",
      subject: "twig/twig",
      targetVersion: "3.20.1",
      details: [found(1, "", "3.1.0")],
      advisories: [{ id: "CVE-2026-3", title: "Sandbox bypass", severity: "medium" }],
    }),
    task({
      urgency: "soon",
      kind: "runtimeUpdate",
      subject: "PHP",
      targetVersion: "8.3.29",
      details: [found(1, "", "8.3.20")],
      advisories: [{ id: "CVE-2026-4", title: "Heap overflow", severity: "high" }],
    }),
    task({
      urgency: "later",
      action: "phpSettings",
      details: [
        found(1, "opcache.enable_file_override", "", "1"),
        found(1, "memory_limit", "128 MB", "min 512 MB"),
      ],
    }),
    task({ urgency: "later", action: "lockStore" }),
    task({ urgency: "later", action: "cacheId" }),
    task({
      urgency: "later",
      kind: "extensionUpdates",
      details: [found(1, "A", "1.0", "1.1"), found(2, "A", "1.0", "1.1"), found(2, "B", "2", "3")],
    }),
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
  formatDateTime: (date: string) => new Date(date).toLocaleDateString(),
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

  it("lists tasks by urgency and names the action, its benefit and the shops", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.findAll("h3").map((h) => h.text().replace(/\s.*/, ""))).toEqual([
      "Today",
      "Soon",
      "When",
    ]);

    const update = wrapper.findAll("button").find((b) => b.text().includes("6.7.10.1"))!;
    expect(update.text()).toContain("Update Shopware 6.7 to 6.7.10.1 or later");
    expect(update.text()).toContain("Closes 2 security advisories");
    expect(update.text()).toContain("2 shops");
    await update.trigger("click");
    const links = wrapper.findAll("li a").map((a) => a.attributes("href"));
    expect(links.filter((href) => href?.includes("detail.checks"))).toHaveLength(2);
    expect(links.some((href) => href?.includes("CVE-2026-1"))).toBe(true);

    // No fixed version is known, so nothing is promised.
    const upgrade = wrapper.findAll("button").find((b) => b.text().includes("6.5"))!;
    expect(upgrade.text()).toContain("Upgrade from Shopware 6.5");
    expect(upgrade.text()).not.toContain("Closes");
  });

  it("says what to do, why, and what was found in each shop", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    const row = (text: string) => wrapper.findAll("li").find((li) => li.text().startsWith(text))!;

    const settings = row("Adjust the PHP settings");
    expect(settings.text()).toContain("opcache.enable_file_override: not set, should be 1 (+1)");
    await settings.find("button").trigger("click");
    expect(settings.text()).toContain("php.ini");
    expect(settings.text()).toContain("memory_limit: 128 MB, should be at least 512 MB");

    // The title already says that it is on.
    expect(row("Replace the admin worker").text()).not.toContain("enabled");

    const library = row("Update the library twig/twig to 3.20.1 or later");
    expect(library.text()).toContain("3.1.0 installed · Closes 1 security advisory");
    await library.find("button").trigger("click");
    expect(library.find("code").text()).toContain(
      'composer update "twig/twig:^3.20.1" --with-all-dependencies',
    );

    // Composer can't update PHP itself.
    const php = row("Update PHP to 8.3.29 or later");
    await php.find("button").trigger("click");
    expect(php.find("code").exists()).toBe(false);

    // Without advice, the message of the check has to do.
    expect(wrapper.text()).toContain("Custom check failed");
  });

  it("has a title and an explanation for every action in both languages", () => {
    const names = Object.keys(en.dashboard.action);
    expect(Object.keys(de.dashboard.action)).toEqual(names);

    const used = [...checkActions.matchAll(/\{"(\w+)", urgency/g)].map((match) => match[1]);
    expect([...new Set(used)].toSorted((a, b) => a.localeCompare(b))).toEqual(
      names.toSorted((a, b) => a.localeCompare(b)),
    );
  });

  it("folds long tuning advice", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).not.toContain("Update 2 extensions");
    await wrapper
      .findAll("button")
      .find((b) => b.text() === "Show 1 more")!
      .trigger("click");
    expect(wrapper.text()).toContain("Update 2 extensions");
  });

  it("says so when there is nothing to do", async () => {
    vi.mocked(getAccountDashboard).mockResolvedValue(answer({ tasks: [] }));
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("All clear");
  });

  it("explains the setup instead of widgets while there are no shops", async () => {
    vi.mocked(getAccountShops).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
    const wrapper = mountComponent();
    await flushPromises();

    expect(wrapper.text()).toContain("Connect your first shop");
    expect(wrapper.text()).toContain("Start setup");
    expect(wrapper.text()).not.toContain("Last Changes");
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
    expect(wrapper.text()).toContain("Replace the admin worker");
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
    expect(wrapper.text()).not.toContain("To do");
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

    await button(wrapper, "Remove To do")!.trigger("click");
    expect(wrapper.text()).not.toContain("Replace the admin worker");
    await button(wrapper, "Cancel")!.trigger("click");
    expect(wrapper.text()).toContain("Replace the admin worker");

    await button(wrapper, "Customize")!.trigger("click");
    await button(wrapper, "Move Shop status down")!.trigger("click");
    vi.mocked(updateDashboard).mockResolvedValue(answer());
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    const call = vi.mocked(updateDashboard).mock.calls[0][0];
    expect(call.path).toEqual({ orgId: "org-1", dashboardId: "default" });
    expect(call.body.widgets.slice(0, 2).map((widget) => widget.type)).toEqual(["tasks", "status"]);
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
    // No second request is needed to show the result.
    vi.mocked(listDashboards).mockClear();
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(vi.mocked(createDashboard).mock.lastCall![0].body).toMatchObject({
      name: "Customer",
      allShops: false,
      shopIds: [2],
    });
    expect(mockRoute.query).toEqual({ dashboard: "customer" });
    expect(wrapper.find("[aria-current=page]").text()).toBe("Customer");
    expect(wrapper.findAll("h3").map((h) => h.text())).not.toContain("Test Shop 1");
    expect(vi.mocked(listDashboards)).not.toHaveBeenCalled();
    expect(vi.mocked(deleteDashboard)).not.toHaveBeenCalled();
  });

  it("does not keep the widgets of the old shops when reloading them fails", async () => {
    mockActiveOrganizationId.value = "org-1";
    mockDashboards(true, { ...customer, widgets: [{ type: "tasks", width: "full" }] });
    mockRoute.query = { dashboard: "customer" };
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("Custom check failed");

    await button(wrapper, "Customize")!.trigger("click");
    await wrapper.findAll("form input[type=radio]")[0].setValue();
    vi.mocked(updateDashboard).mockResolvedValue(answer());
    vi.mocked(getAccountDashboard).mockResolvedValue(answer(undefined, { message: "Down" }));
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(wrapper.text()).not.toContain("Custom check failed");
    expect(button(wrapper, "Try again")).toBeDefined();
  });

  it("does not pull people back who left while a save was running", async () => {
    mockActiveOrganizationId.value = "org-1";
    mockDashboards(true, customer);
    const wrapper = mountComponent();
    await flushPromises();
    await button(wrapper, "+ New dashboard")!.trigger("click");
    await wrapper.find("form input[maxlength]").setValue("Other");
    const pending = Promise.withResolvers<any>();
    vi.mocked(createDashboard).mockReturnValueOnce(pending.promise);
    await wrapper.find("form").trigger("submit");
    mockRoute.query = { dashboard: "customer" };
    await flushPromises();
    pending.resolve(answer({ id: "other" }));
    await flushPromises();
    expect(mockRoute.query).toEqual({ dashboard: "customer" });
    expect(wrapper.find("nav").text()).toContain("Other");
  });

  it("loads the widgets of the dashboard it shows when the address is unknown", async () => {
    mockActiveOrganizationId.value = "org-1";
    mockRoute.query = { dashboard: "customer" };
    vi.mocked(listDashboards).mockResolvedValue(answer(undefined, { message: "Down" }));
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("Test Shop 1");
    expect(vi.mocked(getAccountDashboard)).toHaveBeenLastCalledWith({ query: undefined });
  });
});
