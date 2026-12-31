import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createI18n } from "vue-i18n";

import en from "@/locales/en.json";

const mockPush = vi.hoisted(() => vi.fn());
vi.mock("vue-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue-router")>()),
  useRouter: () => ({
    push: mockPush,
    currentRoute: { value: { fullPath: "/app/organizations/org-1/edit" } },
  }),
}));

vi.mock("@/composables/useSession", () => ({
  clearSession: vi.fn(),
}));

vi.mock("@/api/generated", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/generated")>()),
  signOut: vi.fn(),
}));

import ReauthDialog from "./ReauthDialog.vue";
import { signOut } from "@/api/generated";
import { flagReauthResponse, isReauthResponse, useReauth } from "@/composables/useReauth";
import { useReturnUrl } from "@/composables/useReturnUrl";
import { clearSession } from "@/composables/useSession";

const i18n = createI18n({ legacy: false, locale: "en", messages: { en } });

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
});
