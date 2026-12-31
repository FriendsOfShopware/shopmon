import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createI18n } from "vue-i18n";

import { fullMessages } from "@/test-locales";

const mockPush = vi.hoisted(() => vi.fn());
vi.mock("vue-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue-router")>()),
  useRouter: () => ({
    push: mockPush,
    currentRoute: { value: { fullPath: "/app/organizations/org-1/edit" } },
  }),
}));

const currentSession = vi.hoisted(() => ({
  value: {
    user: { id: "user-1", email: "member@fos.gg" },
    session: { id: "old-session" },
  } as any,
}));
vi.mock("@/composables/useSession", () => ({
  clearSession: vi.fn(),
  fetchSession: vi.fn(),
  useSession: () => ({ session: currentSession }),
}));

vi.mock("@simplewebauthn/browser", () => ({
  startAuthentication: vi.fn(),
}));

vi.mock("@/api/generated", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/generated")>()),
  signOut: vi.fn(),
  signInEmail: vi.fn(),
  getSession: vi.fn(),
  revokeSession: vi.fn(),
  passkeyLoginOptions: vi.fn(),
  passkeyLogin: vi.fn(),
}));

import ReauthDialog from "./ReauthDialog.vue";
import {
  getSession,
  passkeyLogin,
  passkeyLoginOptions,
  revokeSession,
  signInEmail,
  signOut,
} from "@/api/generated";
import { startAuthentication } from "@simplewebauthn/browser";
import { flagReauthResponse, isReauthResponse, useReauth } from "@/composables/useReauth";
import { useReturnUrl } from "@/composables/useReturnUrl";
import { clearSession, fetchSession } from "@/composables/useSession";

const i18n = createI18n({ legacy: false, locale: "en", messages: { en: fullMessages("en") } });

function reauthResponse() {
  return new Response(null, { status: 403, headers: { "X-Shopmon-Reauth-Required": "1" } });
}

describe("reauth", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useReauth().dismiss();
    useReturnUrl().clearReturnUrl();
  });

  it("only treats a marked 403 as a sign-in request", () => {
    expect(isReauthResponse(reauthResponse())).toBe(true);
    expect(isReauthResponse(new Response(null, { status: 403 }))).toBe(false);
    expect(isReauthResponse(new Response(null, { status: 200 }))).toBe(false);
    expect(isReauthResponse(undefined)).toBe(false);
  });

  it("opens the shared dialog for a marked response", () => {
    flagReauthResponse(new Response(null, { status: 403 }));
    expect(useReauth().reauthRequired.value).toBe(false);
    flagReauthResponse(reauthResponse());
    expect(useReauth().reauthRequired.value).toBe(true);
  });

  it("signs out and returns to the current page after signing in again", async () => {
    vi.mocked(signOut).mockResolvedValue({ data: {}, error: undefined } as any);
    localStorage.setItem("shopmon_token", "old-token");
    flagReauthResponse(reauthResponse());
    const wrapper = mount(ReauthDialog, {
      global: { plugins: [i18n], stubs: { teleport: true } },
    });
    await (wrapper.vm as any).signInAgain();
    await flushPromises();

    expect(signOut).toHaveBeenCalled();
    expect(localStorage.getItem("shopmon_token")).toBeNull();
    expect(clearSession).toHaveBeenCalled();
    expect(mockPush).toHaveBeenCalledWith({ name: "account.login" });
    expect(useReturnUrl().getReturnUrl()).toBe("/app/organizations/org-1/edit");
    expect(useReauth().reauthRequired.value).toBe(false);
    wrapper.unmount();
  });

  function mountDialog() {
    return mount(ReauthDialog, {
      global: { plugins: [i18n], stubs: { teleport: true } },
    });
  }

  it("confirms with the password in place, without leaving the page", async () => {
    vi.mocked(signInEmail).mockResolvedValue({
      data: { token: "new-token" },
      error: undefined,
    } as any);
    vi.mocked(getSession).mockResolvedValue({ data: { user: { id: "user-1" } } } as any);
    vi.mocked(revokeSession).mockResolvedValue({ data: {} } as any);
    localStorage.setItem("shopmon_token", "old-token");
    flagReauthResponse(reauthResponse());
    const wrapper = mountDialog();
    const vm = wrapper.vm as any;
    vm.password = "password";
    await vm.confirmWithPassword();

    expect(signInEmail).toHaveBeenCalledWith({
      body: { email: "member@fos.gg", password: "password" },
    });
    expect(localStorage.getItem("shopmon_token")).toBe("new-token");
    expect(revokeSession).toHaveBeenCalledWith({ body: { sessionId: "old-session" } });
    expect(fetchSession).toHaveBeenCalled();
    expect(mockPush).not.toHaveBeenCalled();
    expect(useReauth().reauthRequired.value).toBe(false);
    wrapper.unmount();
  });

  it("refuses a passkey of another account and keeps the old session", async () => {
    vi.mocked(passkeyLoginOptions).mockResolvedValue({
      data: { options: { publicKey: {} }, challengeKey: "k" },
    } as any);
    vi.mocked(startAuthentication).mockResolvedValue({ id: "cred" } as any);
    vi.mocked(passkeyLogin).mockResolvedValue({ data: { token: "other-token" } } as any);
    vi.mocked(getSession).mockResolvedValue({ data: { user: { id: "user-2" } } } as any);
    vi.mocked(signOut).mockResolvedValue({ data: {} } as any);
    localStorage.setItem("shopmon_token", "old-token");
    flagReauthResponse(reauthResponse());
    const wrapper = mountDialog();
    await (wrapper.vm as any).confirmWithPasskey();

    expect(signOut).toHaveBeenCalled();
    expect(localStorage.getItem("shopmon_token")).toBe("old-token");
    expect(revokeSession).not.toHaveBeenCalled();
    expect(useReauth().reauthRequired.value).toBe(true);
    wrapper.unmount();
  });
});
