import { describe, it, expect, vi, beforeEach } from "vite-plus/test";
import { flushPromises, mount } from "@vue/test-utils";
import Register from "./Register.vue";
import { signUpEmail } from "@/api/generated";

// Mock router
vi.mock("@/router", () => ({
  router: {
    push: vi.fn(),
  },
}));

// Mock vue-router for RouterLink and useRouter
const mockPush = vi.fn();
const mockQuery = vi.hoisted(() => ({}) as Record<string, string>);
vi.mock("vue-router", () => ({
  useRouter: () => ({
    push: mockPush,
  }),
  useRoute: () => ({ query: mockQuery }),
  RouterLink: {
    name: "RouterLink",
    props: ["to"],
    template: "<a :href=\"typeof to === 'string' ? to : to?.name\"><slot /></a>",
  },
}));

vi.mock("@/api/generated", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/generated")>()),
  signUpEmail: vi.fn(),
}));

// Mock useAlert composable
vi.mock("@/composables/useAlert", () => ({
  useAlert: () => ({
    success: vi.fn(),
    error: vi.fn(),
  }),
}));

describe("Register", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    delete mockQuery.invitation;
  });

  it("shows the invitation hint when signing up from an invitation", () => {
    expect(mountComponent().find('[data-testid="invitation-hint"]').exists()).toBe(false);

    mockQuery.invitation = "inv-1";
    expect(mountComponent().find('[data-testid="invitation-hint"]').exists()).toBe(true);
  });

  it("keeps the invitation on the sign-in link", () => {
    const signInTarget = () =>
      JSON.parse(
        mountComponent()
          .findAll("a")
          .find((a) => a.text() === "Sign in to your account")!
          .attributes("href")!,
      );
    expect(signInTarget()).toEqual({ name: "account.login" });

    mockQuery.invitation = "inv-1";
    expect(signInTarget()).toEqual({ name: "account.login", query: { invitation: "inv-1" } });
  });

  it("sends the invitation with the signup request", async () => {
    mockQuery.invitation = "inv-1";
    vi.mocked(signUpEmail).mockResolvedValue({
      data: { status: "ok" },
      error: undefined,
      request: new Request("http://localhost"),
      response: new Response(),
    });
    const wrapper = mountComponent();
    const inputs = wrapper.findAll("input");
    await inputs[0]!.setValue("Invitee");
    await wrapper.find('input[type="email"]').setValue("invitee@example.com");
    await wrapper.find('input[type="password"]').setValue("password123!");
    await wrapper.find("form").trigger("submit");
    await flushPromises();

    await vi.waitFor(() => expect(signUpEmail).toHaveBeenCalled(), { interval: 5 });
    await flushPromises();
    // Remembered so the first sign-in after email confirmation accepts it.
    expect(localStorage.getItem("shopmon-pending-invitation")).toBe("inv-1");
    localStorage.clear();
    expect(signUpEmail).toHaveBeenCalledWith({
      body: {
        email: "invitee@example.com",
        password: "password123!",
        name: "Invitee",
        invitationId: "inv-1",
      },
    });
  });

  function mountComponent() {
    return mount(Register);
  }

  it("renders successfully", () => {
    const wrapper = mountComponent();
    expect(wrapper.exists()).toBe(true);
  });

  it("displays page title", () => {
    const wrapper = mountComponent();
    expect(wrapper.find("h1").text()).toBe("Create account");
  });

  it("has display name input field", () => {
    const wrapper = mountComponent();
    // The display name input is the first text input
    const inputs = wrapper.findAll("input");
    expect(inputs.length).toBeGreaterThanOrEqual(2);
  });

  it("has email input field", () => {
    const wrapper = mountComponent();
    const input = wrapper.find('input[type="email"]');
    expect(input.exists()).toBe(true);
  });

  it("has password input field", () => {
    const wrapper = mountComponent();
    const input = wrapper.find('input[type="password"]');
    expect(input.exists()).toBe(true);
  });

  it("has register button", () => {
    const wrapper = mountComponent();
    const button = wrapper.find('button[type="submit"]');
    expect(button.exists()).toBe(true);
    expect(button.text()).toContain("Register");
  });

  it("has link to login", () => {
    const wrapper = mountComponent();
    expect(wrapper.text()).toContain("Already have an account?");
    expect(wrapper.text()).toContain("Sign in to your account");
  });

  it("has form element with submit handler", () => {
    const wrapper = mountComponent();
    const form = wrapper.find("form");
    expect(form.exists()).toBe(true);
  });

  it("has display name label", () => {
    const wrapper = mountComponent();
    // The component uses FormLabel instead of a placeholder attribute
    expect(wrapper.text()).toContain("Display Name");
  });

  it("has email label", () => {
    const wrapper = mountComponent();
    // The component uses FormLabel instead of a placeholder attribute
    expect(wrapper.text()).toContain("Email address");
  });
});
