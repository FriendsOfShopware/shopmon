import { describe, it, expect, vi, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { defineComponent, ref } from "vue";
import Settings from "./Settings.vue";

const mockPush = vi.hoisted(() => vi.fn());
vi.mock("vue-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue-router")>()),
  useRouter: () => ({ push: mockPush }),
}));

const MainContainerStub = defineComponent({ template: "<div><slot /></div>" });
const FormGroupStub = defineComponent({ template: "<div><slot /></div>" });
const DataTableStub = defineComponent({ template: "<div><slot /></div>" });
const DeleteConfirmationModalStub = defineComponent({ template: "<div><slot /></div>" });

const mockSessionData = {
  user: {
    id: "user-1",
    name: "John Doe",
    email: "john@example.com",
    emailVerified: true,
    image: null,
    role: "user",
  },
  session: {
    id: "session-1",
    userId: "user-1",
    expiresAt: "2099-01-01",
    activeOrganizationId: "org-1",
  },
};

vi.mock("@/composables/useSession", () => ({
  clearSession: vi.fn(),
  useSession: () => ({
    session: ref(mockSessionData),
    loading: ref(false),
    fetchSession: vi.fn(),
  }),
}));

vi.mock("@/api/generated", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/generated")>()),
  changeEmail: vi.fn(),
  deletePasskey: vi.fn(),
  revokeSession: vi.fn(),
  unsubscribeFromEnvironment: vi.fn(),
  listUserPasskeys: vi.fn(),
  listSessions: vi.fn(),
  listAccounts: vi.fn(),
  getAccountOrganizations: vi.fn(),
  getAccountSubscribedEnvironments: vi.fn(),
  getNotificationPreferences: vi.fn(),
  getNotificationEventTypes: vi.fn(),
  passkeyRegisterOptions: vi.fn(),
  passkeyRegister: vi.fn(),
  signOut: vi.fn(),
}));

const mockError = vi.hoisted(() => vi.fn());
vi.mock("@/composables/useAlert", () => ({
  useAlert: () => ({
    error: mockError,
    success: vi.fn(),
  }),
}));

vi.mock("@simplewebauthn/browser", () => ({
  startRegistration: vi.fn(),
}));

import { clearSession } from "@/composables/useSession";
import {
  changeEmail,
  deletePasskey,
  revokeSession,
  unsubscribeFromEnvironment,
  getAccountOrganizations,
  getAccountSubscribedEnvironments,
  getNotificationEventTypes,
  getNotificationPreferences,
  listAccounts,
  listSessions,
  listUserPasskeys,
  passkeyRegister,
  passkeyRegisterOptions,
  signOut,
} from "@/api/generated";
import { startRegistration } from "@simplewebauthn/browser";

describe("Settings", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(listUserPasskeys).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(listSessions).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(listAccounts).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(getAccountOrganizations).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(getAccountSubscribedEnvironments).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(getNotificationPreferences).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
    vi.mocked(getNotificationEventTypes).mockResolvedValue({
      data: [],
      error: undefined,
      response: new Response(),
    } as any);
  });

  function mountComponent() {
    return mount(Settings, {
      global: {
        stubs: {
          MainContainer: MainContainerStub,
          FormGroup: FormGroupStub,
          DataTable: DataTableStub,
          DeleteConfirmationModal: DeleteConfirmationModalStub,
        },
      },
    });
  }

  it.each([true, false])(
    "clears the session after a saved email change (mail sent: %s)",
    async (sent) => {
      vi.mocked(changeEmail).mockResolvedValue({
        data: { status: "ok", emailVerificationSent: sent },
        error: undefined,
        response: new Response(),
      });
      localStorage.setItem("shopmon_token", "old-token");
      const wrapper = mountComponent();
      await flushPromises();
      await wrapper.find("#email").setValue("new@example.com");
      await wrapper.find("#emailCurrentPassword").setValue("password123!");
      await (wrapper.vm as any).saveEmail();
      expect(localStorage.getItem("shopmon_token")).toBeNull();
      expect(clearSession).toHaveBeenCalled();
      expect(mockPush).toHaveBeenCalledWith({ name: "account.login" });
      if (!sent) {
        expect(mockError).toHaveBeenCalledWith(
          expect.stringContaining("updated and you have been signed out"),
        );
      }
      wrapper.unmount();
    },
  );

  it("renders page title", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.find("h1").text()).toBe("Settings");
  });

  it("populates form with user session name", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    const nameInput = wrapper.find('input[type="text"]');
    expect(nameInput.exists()).toBe(true);
    expect((nameInput.element as HTMLInputElement).value).toBe("John Doe");
  });

  it("populates form with user session email", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    const emailInput = wrapper.find('input[type="email"]');
    expect(emailInput.exists()).toBe(true);
    expect((emailInput.element as HTMLInputElement).value).toBe("john@example.com");
  });

  it("shows security section with passkeys and sessions", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("Passkey Devices");
    expect(wrapper.text()).toContain("Sessions");
  });

  it("shows danger zone section with delete account button", async () => {
    const wrapper = mountComponent();
    await flushPromises();
    expect(wrapper.text()).toContain("Delete account");
  });

  it("calls list APIs on mount", async () => {
    mountComponent();
    await flushPromises();
    expect(listUserPasskeys).toHaveBeenCalled();
    expect(listSessions).toHaveBeenCalled();
    expect(listAccounts).toHaveBeenCalled();
    expect(getAccountOrganizations).toHaveBeenCalled();
  });
  it.each([
    ["removePasskey", deletePasskey, listUserPasskeys, "passkey"],
    ["removeSession", revokeSession, listSessions, { id: "session" }],
    ["unsubscribeFromEnvironment", unsubscribeFromEnvironment, getAccountSubscribedEnvironments, 1],
  ] as const)(
    "%s reports resolved errors without reloading state",
    async (action, mutation, loader, arg) => {
      vi.mocked(mutation).mockResolvedValue({ error: { message: "Request rejected" } } as any);
      const wrapper = mountComponent();
      await flushPromises();
      await (wrapper.vm as any)[action](arg);
      expect(mockError).toHaveBeenCalledWith("Request rejected");
      expect(loader).toHaveBeenCalledTimes(1);
      wrapper.unmount();
    },
  );

  describe("adding a passkey", () => {
    it("asks to sign in again when the session is too old", async () => {
      vi.mocked(passkeyRegisterOptions).mockResolvedValue({
        data: undefined,
        error: { message: "recent sign-in required to add a passkey" },
        response: new Response(null, { status: 403 }),
      } as any);
      const wrapper = mountComponent();
      await flushPromises();
      const vm = wrapper.vm as any;
      vm.passKeyName = "YubiKey";
      await vm.createPasskey();

      expect(vm.passkeyReauthRequired).toBe(true);
      expect(startRegistration).not.toHaveBeenCalled();
      expect(mockError).not.toHaveBeenCalled();
      wrapper.unmount();
    });

    it("signs out and returns to settings after signing in again", async () => {
      vi.mocked(signOut).mockResolvedValue({
        data: {},
        error: undefined,
        response: new Response(),
      } as any);
      localStorage.setItem("shopmon_token", "old-token");
      const wrapper = mountComponent();
      await flushPromises();
      await (wrapper.vm as any).signInAgainForPasskey();

      expect(signOut).toHaveBeenCalled();
      expect(localStorage.getItem("shopmon_token")).toBeNull();
      expect(clearSession).toHaveBeenCalled();
      expect(mockPush).toHaveBeenCalledWith({ name: "account.login" });
      const { useReturnUrl } = await import("@/composables/useReturnUrl");
      expect(useReturnUrl().getReturnUrl()).toBe("/app/settings");
      wrapper.unmount();
    });

    it("registers the passkey when the session is recent", async () => {
      vi.mocked(passkeyRegisterOptions).mockResolvedValue({
        data: { options: { publicKey: {} }, challengeKey: "key" },
        error: undefined,
        response: new Response(),
      } as any);
      vi.mocked(startRegistration).mockResolvedValue({ id: "cred" } as any);
      vi.mocked(passkeyRegister).mockResolvedValue({
        data: { id: "pk-1", name: "YubiKey" },
        error: undefined,
        response: new Response(),
      } as any);
      const wrapper = mountComponent();
      await flushPromises();
      const vm = wrapper.vm as any;
      vm.passKeyName = "YubiKey";
      await vm.createPasskey();

      expect(vm.passkeyReauthRequired).toBe(false);
      expect(passkeyRegister).toHaveBeenCalledWith({
        body: { challengeKey: "key", name: "YubiKey", id: "cred" },
      });
      wrapper.unmount();
    });
  });
});
