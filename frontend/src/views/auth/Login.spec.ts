import { describe, it, expect, vi, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import Login from "./Login.vue";

// Mock router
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
  sendVerificationEmail: vi.fn(),
  signInEmail: vi.fn(),
  signInSocial: vi.fn(),
  signInSso: vi.fn(),
  passkeyLoginOptions: vi.fn(),
  passkeyLogin: vi.fn(),
}));

// Mock useSession composable
vi.mock("@/composables/useSession", () => ({
  useSession: () => ({
    session: { value: { user: { id: "1", email: "test@example.com" }, session: {} } },
    loading: { value: false },
    fetchSession: vi.fn(),
  }),
  fetchSession: vi.fn(),
}));

// Mock useAlert composable
const mockAlertError = vi.hoisted(() => vi.fn());
vi.mock("@/composables/useAlert", () => ({
  useAlert: () => ({
    error: mockAlertError,
    success: vi.fn(),
  }),
}));

vi.mock("@simplewebauthn/browser", () => ({
  startAuthentication: vi.fn(),
}));

// Mock useReturnUrl composable
const mockReturnUrl = vi.hoisted(() => ({ value: null as string | null }));
vi.mock("@/composables/useReturnUrl", () => ({
  useReturnUrl: () => ({
    returnUrl: mockReturnUrl,
    clearReturnUrl: vi.fn(),
  }),
}));

import {
  passkeyLogin,
  passkeyLoginOptions,
  sendVerificationEmail,
  signInEmail,
} from "@/api/generated";
import { startAuthentication } from "@simplewebauthn/browser";

describe("Login", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    delete mockQuery.invitation;
  });

  function mountComponent() {
    return mount(Login);
  }

  it("opens a remembered invitation after signing in", async () => {
    // The router guard sets this whenever the login page opens.
    mockReturnUrl.value = "/app/dashboard";
    localStorage.setItem("shopmon-pending-invitation", "inv-1");
    vi.mocked(signInEmail).mockResolvedValue({
      data: { token: "tok" },
      error: undefined,
      request: new Request("http://localhost"),
      response: new Response(),
    } as never);
    const wrapper = mountComponent();
    await wrapper.find('input[type="email"]').setValue("invitee@example.com");
    await wrapper.find('input[type="password"]').setValue("password123!");
    await wrapper.find("form").trigger("submit");
    await vi.waitFor(() => expect(mockPush).toHaveBeenCalled(), { interval: 5 });

    expect(mockPush).toHaveBeenCalledWith("/app/organizations/accept/inv-1");
    expect(localStorage.getItem("shopmon-pending-invitation")).toBeNull();
    mockReturnUrl.value = null;
  });

  it("shows the invitation hint only when coming from an invitation", () => {
    expect(mountComponent().find('[data-testid="invitation-hint"]').exists()).toBe(false);

    mockQuery.invitation = "inv-1";
    const wrapper = mountComponent();
    expect(wrapper.find('[data-testid="invitation-hint"]').exists()).toBe(true);
    expect(wrapper.text()).toContain("Create an account");
  });

  it("can resend confirmation without a password", async () => {
    vi.mocked(sendVerificationEmail).mockResolvedValue({
      data: { status: "ok" },
      error: undefined,
      response: new Response(),
    });
    const wrapper = mountComponent();
    await wrapper.find('input[type="email"]').setValue("passkey@example.com");
    await flushPromises();
    const resend = wrapper
      .findAll("button")
      .find((button) => button.text() === "Resend confirmation email");
    expect(resend).toBeDefined();
    await resend!.trigger("click");
    await flushPromises();
    expect(sendVerificationEmail).toHaveBeenCalledWith({ body: { email: "passkey@example.com" } });
    wrapper.unmount();
  });

  it("renders successfully", () => {
    const wrapper = mountComponent();
    expect(wrapper.exists()).toBe(true);
  });

  it("displays sign in heading", () => {
    const wrapper = mountComponent();
    expect(wrapper.find("h1").text()).toBe("Sign in to your account");
  });

  it("displays link to create account", () => {
    const wrapper = mountComponent();
    expect(wrapper.text()).toContain("New to Shopmon?");
    expect(wrapper.text()).toContain("Create an account");
  });

  it("has email input field", () => {
    const wrapper = mountComponent();
    const emailInput = wrapper.find('input[type="email"]');
    expect(emailInput.exists()).toBe(true);
    // The component uses FormLabel instead of a placeholder attribute
    expect(wrapper.text()).toContain("Email address");
  });

  it("has password input field", () => {
    const wrapper = mountComponent();
    const passwordInput = wrapper.find('input[type="password"]');
    expect(passwordInput.exists()).toBe(true);
    // The component uses FormLabel instead of a placeholder attribute
    expect(wrapper.text()).toContain("Password");
  });

  it("has sign in button", () => {
    const wrapper = mountComponent();
    const signInButton = wrapper.find('button[type="submit"]');
    expect(signInButton.exists()).toBe(true);
    expect(signInButton.text()).toContain("Sign in");
  });

  it("has forgot password link", () => {
    const wrapper = mountComponent();
    expect(wrapper.text()).toContain("Forgot your password?");
  });

  it("has passkey login button", () => {
    const wrapper = mountComponent();
    const passkeyButton = wrapper.findAll("button").find((b) => b.text().includes("Passkey"));
    expect(passkeyButton).toBeTruthy();
  });

  it("has GitHub login button", () => {
    const wrapper = mountComponent();
    const githubButton = wrapper.findAll("button").find((b) => b.text().includes("GitHub"));
    expect(githubButton).toBeTruthy();
  });

  it("has SSO section with email input", () => {
    const wrapper = mountComponent();
    expect(wrapper.text()).toContain("Enterprise SSO");
    expect(wrapper.text()).toContain("Use your company email to sign in with SSO");

    const ssoInput = wrapper
      .findAll("input")
      .find((i) => i.attributes("placeholder")?.includes("work email"));
    expect(ssoInput).toBeTruthy();
  });

  it("has form element", () => {
    const wrapper = mountComponent();
    const form = wrapper.find("form");
    expect(form.exists()).toBe(true);
  });

  it("displays divider between login methods", () => {
    const wrapper = mountComponent();
    expect(wrapper.text()).toContain("Or");
  });

  describe("passkey sign-in", () => {
    const passkeyHint =
      "Passkey sign-in was cancelled or not allowed. If you use a security key, make sure it has a PIN set up, then try again.";

    function mockLoginOptions() {
      vi.mocked(passkeyLoginOptions).mockResolvedValue({
        data: { options: { publicKey: { challenge: "c" } }, challengeKey: "key" },
        error: undefined,
      } as never);
    }

    async function clickPasskey() {
      const wrapper = mountComponent();
      const button = wrapper.findAll("button").find((b) => b.text().includes("Passkey"));
      await button!.trigger("click");
      await flushPromises();
      return wrapper;
    }

    it("explains a missing PIN when the browser refuses the passkey", async () => {
      mockLoginOptions();
      const refused = new Error("The operation either timed out or was not allowed.");
      refused.name = "NotAllowedError";
      vi.mocked(startAuthentication).mockRejectedValue(refused);

      await clickPasskey();

      expect(mockAlertError).toHaveBeenCalledWith(passkeyHint);
      expect(passkeyLogin).not.toHaveBeenCalled();
    });

    it("explains a missing PIN when the server refuses the passkey", async () => {
      mockLoginOptions();
      vi.mocked(startAuthentication).mockResolvedValue({ id: "cred" } as never);
      vi.mocked(passkeyLogin).mockResolvedValue({
        data: undefined,
        error: { message: "authentication failed" },
      } as never);

      await clickPasskey();

      expect(mockAlertError).toHaveBeenCalledWith(passkeyHint);
    });

    it("shows other browser errors unchanged", async () => {
      mockLoginOptions();
      vi.mocked(startAuthentication).mockRejectedValue(new Error("Something else"));

      await clickPasskey();

      expect(mockAlertError).toHaveBeenCalledWith("Something else");
    });
  });
});
