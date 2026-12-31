import { describe, it, expect, beforeEach, vi } from "vitest";

// Use the real locale catalogs so the test exercises actual keys.
vi.mock("@/i18n", async () => {
  const { createI18n } = await import("vue-i18n");
  const { fullMessages } = await import("@/test-locales");
  const en = fullMessages("en");
  const de = fullMessages("de");
  return {
    i18n: createI18n({
      legacy: false,
      locale: "en",
      fallbackLocale: "en",
      messages: { en, de } as any,
    }),
  };
});

import { i18n } from "@/i18n";
import {
  translateAccountChange,
  translateAccountHint,
  notificationReasons,
  translateCheckMessage,
  translateNotificationMessage,
  translateNotificationTitle,
  translateReason,
} from "@/helpers/i18n";
import type { EnvironmentCheck as Check, Notification } from "@/api/generated";

function check(partial: Partial<Check>): Check {
  return { id: "x", level: "green", message: "", ...partial } as Check;
}

describe("translateCheckMessage", () => {
  beforeEach(() => {
    (i18n.global.locale as unknown as { value: string }).value = "en";
  });

  it("renders a known key", () => {
    expect(translateCheckMessage(check({ messageKey: "check.frosh.phpOutdated" }))).toBe(
      "PHP version is outdated",
    );
  });

  it("interpolates params", () => {
    expect(
      translateCheckMessage(check({ messageKey: "check.task.overdue", params: { name: "foo" } })),
    ).toBe("Scheduled task 'foo' is overdue");
  });

  it.each([
    ["en", "HTTPS supports post-quantum key exchange (X25519MLKEM768)."],
    ["de", "HTTPS unterstützt einen Post-Quanten-Schlüsselaustausch (X25519MLKEM768)."],
  ])("renders post-quantum HTTPS checks in %s", (locale, expected) => {
    (i18n.global.locale as unknown as { value: string }).value = locale;
    expect(
      translateCheckMessage(
        check({
          id: "https.post_quantum",
          messageKey: "check.https.postQuantumSupported",
          params: { group: "X25519MLKEM768" },
        }),
      ),
    ).toBe(expected);
    expect(
      translateCheckMessage(
        check({
          id: "https.post_quantum",
          level: "yellow",
          messageKey: "check.https.postQuantumUnsupported",
        }),
      ),
    ).toContain("TLS 1.3");
  });

  it.each([
    ["en", "HTTPS certificate is valid until 2027-01-01T00:00:00Z."],
    ["de", "HTTPS-Zertifikat ist bis 2027-01-01T00:00:00Z gültig."],
  ])("renders certificate expiry checks in %s", (locale, expected) => {
    (i18n.global.locale as unknown as { value: string }).value = locale;
    const params = { expiresAt: "2027-01-01T00:00:00Z" };
    expect(
      translateCheckMessage(
        check({
          id: "https.certificate_expiry",
          messageKey: "check.https.certificateValid",
          params,
        }),
      ),
    ).toBe(expected);
    const warning = translateCheckMessage(
      check({
        id: "https.certificate_expiry",
        level: "yellow",
        messageKey: "check.https.certificateExpiring",
        params,
      }),
    );
    expect(warning).toContain(params.expiresAt);
    expect(warning).toContain(
      locale === "en" ? "less than 7 days remaining" : "weniger als 7 Tage verbleibend",
    );
  });

  it("appends the recommendation suffix when current/recommended present", () => {
    expect(
      translateCheckMessage(
        check({
          messageKey: "check.frosh.phpOutdated",
          params: { current: "7.4", recommended: "8.2" },
        }),
      ),
    ).toBe("PHP version is outdated (current: 7.4, recommended: 8.2)");
  });

  it("falls back to the snippet param for an unknown key", () => {
    expect(
      translateCheckMessage(
        check({
          messageKey: "check.frosh.somethingCustom",
          params: { snippet: "somethingCustom" },
        }),
      ),
    ).toBe("somethingCustom");
  });

  it("falls back to the stored message when no key is set", () => {
    expect(translateCheckMessage(check({ message: "legacy English text" }))).toBe(
      "legacy English text",
    );
  });

  it("renders in the active locale", () => {
    (i18n.global.locale as unknown as { value: string }).value = "de";
    expect(translateCheckMessage(check({ messageKey: "check.frosh.phpOutdated" }))).toBe(
      "PHP-Version ist veraltet",
    );
  });
});

describe("translateNotification", () => {
  beforeEach(() => {
    (i18n.global.locale as unknown as { value: string }).value = "en";
  });

  function notification(partial: Partial<Notification>): Notification {
    return {
      id: 1,
      userId: "u",
      key: "k",
      level: "warning",
      title: "",
      message: "",
      link: null,
      read: false,
      createdAt: "2026-01-01T00:00:00Z",
      ...partial,
    } as Notification;
  }

  it("renders title/message from keys with params", () => {
    const n = notification({
      titleKey: "notification.statusDegraded.title",
      messageKey: "notification.statusDegraded.message",
      params: { name: "Shop", from: "green", to: "red" },
    });
    expect(translateNotificationTitle(n)).toBe("Environment: Shop status changed");
    expect(translateNotificationMessage(n)).toBe("Status changed from green to red");
  });

  it.each([
    ["en", "Environment: Shop HTTPS certificate expires soon"],
    ["de", "Umgebung: Shop HTTPS-Zertifikat läuft bald ab"],
  ])("renders certificate expiry alerts in %s", (locale, expected) => {
    (i18n.global.locale as unknown as { value: string }).value = locale;
    const n = notification({
      titleKey: "notification.certificateExpiring.title",
      messageKey: "notification.certificateExpiring.message",
      params: { name: "Shop", expiresAt: "2027-01-01T00:00:00Z" },
    });
    expect(translateNotificationTitle(n)).toBe(expected);
    expect(translateNotificationMessage(n)).toContain("2027-01-01T00:00:00Z");
    expect(translateNotificationMessage(n)).toContain(
      locale === "en" ? "less than 7 days remaining" : "weniger als 7 Tage verbleibend",
    );
  });

  it("falls back to stored title/message for legacy rows", () => {
    const n = notification({ title: "Legacy title", message: "Legacy message" });
    expect(translateNotificationTitle(n)).toBe("Legacy title");
    expect(translateNotificationMessage(n)).toBe("Legacy message");
  });

  it("extracts reasons from params", () => {
    const reasons = [{ level: "red", messageKey: "check.worker.enabled" }];
    const n = notification({ params: { reasons } });
    expect(notificationReasons(n)).toHaveLength(1);
    expect(translateReason(notificationReasons(n)[0])).toBe(
      "The admin worker is enabled. This can cause performance issues. Consider using the CLI worker instead.",
    );
  });

  it("returns no reasons when absent", () => {
    expect(notificationReasons(notification({}))).toEqual([]);
  });

  it("renders a singular advisory alert", () => {
    const n = notification({
      titleKey: "notification.advisoryDetected.titleOne",
      messageKey: "notification.advisoryDetected.messageOne",
      params: { name: "Demo · Production", count: 1 },
    });
    expect(translateNotificationTitle(n)).toBe(
      "Environment: Demo · Production has a new security advisory",
    );
    expect(translateNotificationMessage(n)).toBe("1 new advisory affects this environment");
  });

  it("renders an advisory reason with severity, id, package, and fix", () => {
    const reason = {
      level: "red",
      messageKey: "check.security.advisoryAlert",
      params: {
        severity: "High",
        title: "SSE buffer grows unbounded",
        id: "CVE-2026-1234",
        package: "mcp/sdk",
        installedVersion: "1.2.3",
        current: "1.2.3",
        recommended: "1.2.4",
      },
    };
    expect(translateReason(reason)).toBe(
      "High: SSE buffer grows unbounded (CVE-2026-1234) — mcp/sdk 1.2.3 (current: 1.2.3, recommended: 1.2.4)",
    );
  });

  describe("account monitoring", () => {
    // Every change kind the backend can emit needs a catalog entry in both
    // locales, or a real finding renders as a bare key.
    const changeKinds = [
      "new_admin_user",
      "new_user",
      "new_admin_integration",
      "new_integration",
      "new_managed_integration",
      "new_acl_role",
      "admin_granted",
      "roles_added",
      "role_privileges_grown",
      "access_keys_added",
      "reactivated",
      "password_recovery_opened",
      "admin_revoked",
      "roles_removed",
      "role_privileges_shrunk",
      "access_keys_removed",
      "deactivated",
      "deleted",
      "password_changed",
      "password_recovery_closed",
    ];

    function messageKey(change: string): string {
      const [head, ...rest] = change.split("_");
      return `check.account.${head}${rest.map((p) => p[0].toUpperCase() + p.slice(1)).join("")}`;
    }

    it.each(changeKinds)("has an English and a German message for %s", (change) => {
      const key = messageKey(change);
      expect(i18n.global.te(key, "en")).toBe(true);
      expect(i18n.global.te(key, "de")).toBe(true);
    });

    it.each(["unusedAdminIntegration", "userWithApiKeys", "passwordRecoveryPending"])(
      "has an English and a German hint for %s",
      (hint) => {
        expect(i18n.global.te(`accounts.posture.${hint}`, "en")).toBe(true);
        expect(i18n.global.te(`accounts.posture.${hint}`, "de")).toBe(true);
      },
    );

    it("renders a finding with its masked label", () => {
      expect(
        translateAccountChange({
          id: 1,
          level: "red",
          kind: "user",
          change: "new_admin_user",
          label: "b***@e***.de",
          messageKey: "check.account.newAdminUser",
          params: { label: "b***@e***.de" },
          detectedAt: "2026-10-29T07:00:00Z",
          checkId: "account.user.abc.new_admin_user",
        }),
      ).toBe("New administrator account b***@e***.de was created");
    });

    it("renders a posture hint", () => {
      expect(
        translateAccountHint({ hint: "userWithApiKeys", kind: "user", label: "a***@e***.de" }),
      ).toBe("User account has its own API access keys");
    });
  });
});
