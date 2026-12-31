import { describe, expect, it } from "vitest";
import { i18n, loadI18nSections, loadLocale } from "./i18n";
import { fullMessages } from "./test-locales";

function keys(value: unknown, prefix = ""): string[] {
  if (typeof value !== "object" || value === null) return [prefix];
  return Object.entries(value).flatMap(([key, child]) =>
    keys(child, prefix ? `${prefix}.${key}` : key),
  );
}

describe("i18n sections", () => {
  it("has the same keys in English and German", () => {
    // Only the active locale's sections load, so a missing German key would
    // show the raw key instead of falling back to English.
    expect(keys(fullMessages("de")).sort()).toEqual(keys(fullMessages("en")).sort());
  });

  it("loads a section on demand and again after a locale switch", async () => {
    const t = i18n.global.t as (key: string) => string;
    expect(i18n.global.te("privacy.title")).toBe(false);

    await loadI18nSections(["privacy"]);
    expect(t("privacy.title")).toBe(fullMessages("en").privacy.title);

    await loadLocale("de");
    expect(t("privacy.title")).toBe(fullMessages("de").privacy.title);
    await loadLocale("en");
  });
});
