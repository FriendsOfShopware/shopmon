import { afterEach, beforeAll, describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { fullMessages } from "@/test-locales";

const de = fullMessages("de");
import { setTestLocale, testI18n } from "@/test-setup";
import type { AccountChangelog } from "@/api/generated";
import ShopChangelog from "./ShopChangelog.vue";

describe("ShopChangelog", () => {
  beforeAll(() => {
    setTestLocale("de", de);
    setTestLocale("en");
  });

  afterEach(() => {
    setTestLocale("en");
  });

  describe.each(["en", "de"])("%s", (locale) => {
    it.each(["oldShopwareVersion", "newShopwareVersion"] as const)(
      "renders %s as literal text",
      (field) => {
        setTestLocale(locale);
        const payload = '<img src=x onerror="alert(document.domain)"><svg onload="alert(1)"></svg>';
        const changelog: AccountChangelog = {
          id: 1,
          date: "2026-10-25T00:00:00Z",
          environmentId: 1,
          environmentName: "Production",
          environmentOrganizationId: "org-1",
          environmentOrganizationName: "Organization",
          environmentShopName: "Shop",
          extensions: [],
          oldShopwareVersion: "6.6.0.0",
          newShopwareVersion: "6.7.0.0",
          [field]: payload,
        };
        const wrapper = mount(ShopChangelog, {
          props: { show: true, changelog },
          global: {
            stubs: {
              Dialog: { template: "<div><slot /></div>" },
              DialogContent: { template: "<div><slot /></div>" },
              DialogHeader: { template: "<div><slot /></div>" },
              DialogTitle: { template: "<h2><slot /></h2>" },
              DialogDescription: { template: "<div><slot /></div>" },
            },
          },
        });

        const update = wrapper.get("span");
        expect(update.text()).toBe(
          testI18n.global.t("changelogModal.shopwareUpdate", {
            oldVersion: changelog.oldShopwareVersion,
            newVersion: changelog.newShopwareVersion,
          }),
        );
        expect(update.text()).toContain(payload);
        expect(update.element.children).toHaveLength(0);
        expect(wrapper.find("img, [onerror], [onload]").exists()).toBe(false);
        wrapper.unmount();
      },
    );
  });
});
