import { enableAutoUnmount, mount, RouterLinkStub } from "@vue/test-utils";
import { afterEach, describe, expect, it } from "vitest";
import type { AdvisoryUpdate, AdvisoryUpdates as Data, AdvisoryUpdateShop } from "@/api/generated";
import AdvisoryUpdates from "./AdvisoryUpdates.vue";

enableAutoUnmount(afterEach);

function shop(id: number, installedVersion = "6.7.8.0"): AdvisoryUpdateShop {
  return {
    environmentId: id,
    environmentName: "Production",
    shopId: id,
    shopName: `Shop ${id}`,
    installedVersion,
  };
}

function update(overrides: Partial<AdvisoryUpdate> = {}): AdvisoryUpdate {
  return {
    subject: "Shopware",
    line: "6.7",
    targetVersion: "6.7.17.1",
    needsShopware: false,
    urgent: true,
    packages: [],
    advisories: [1, 2, 3, 4].map((id) => ({
      id: `CVE-${id}`,
      title: `Flaw ${id}`,
      severity: "high",
    })),
    shops: [shop(1)],
    ...overrides,
  };
}

function render(data: Partial<Data>) {
  return mount(AdvisoryUpdates, {
    props: {
      data: {
        updates: [],
        protected: [],
        advisoryCount: 0,
        shopsWithoutPackages: 0,
        ...data,
      },
    },
    global: { stubs: { RouterLink: RouterLinkStub } },
  });
}

function button(wrapper: ReturnType<typeof render>, text: string) {
  return wrapper.findAll("button").find((item) => item.text().includes(text))!;
}

describe("advisory updates", () => {
  it("separates what can't wait and names updates in plain words", () => {
    const wrapper = render({
      updates: [
        update(),
        update({
          subject: "Symfony",
          line: "7",
          targetVersion: "7.4.27",
          urgent: false,
          packages: ["symfony/http-kernel", "symfony/mime"],
        }),
        update({ subject: "phpseclib/phpseclib", line: "3", targetVersion: null, urgent: false }),
        update({ subject: "php", line: "8.3", targetVersion: "8.3.30", urgent: false }),
      ],
    });
    const [now, next] = wrapper.findAll("section");
    expect(now.text()).toContain("Update Shopware to 6.7.17.1");
    expect(now.text()).toContain("Closes 4 advisories · 1 shop");
    expect(next.text()).toContain("Update Symfony to 7.4.27");
    expect(next.text()).toContain("Closes 4 advisories in 2 packages");
    expect(next.text()).toContain("Update phpseclib to a fixed version");
    expect(next.text()).toContain("4 open advisories");
    expect(next.text()).toContain("Update PHP 8.3 to 8.3.30");
  });

  it("tells release lines of the same software apart", () => {
    const wrapper = render({
      updates: [update({ targetVersion: null }), update({ line: "6.6", targetVersion: null })],
    });
    expect(wrapper.text()).toContain("Update Shopware 6.7 to a fixed version");
    expect(wrapper.text()).toContain("Update Shopware 6.6 to a fixed version");
  });

  it("names the Shopware update when Symfony can't be updated alone", () => {
    const wrapper = render({
      updates: [
        update({ subject: "Symfony", line: "7.2", targetVersion: null, needsShopware: true }),
      ],
    });
    expect(wrapper.text()).toContain(
      "Update to a Shopware release that comes with a fixed Symfony",
    );
  });

  it("opens the urgent update with its shops, advisories and the plugin", async () => {
    const wrapper = render({
      updates: [update({ plugin: { version: "4.0.12", advisoryCount: 3 } })],
    });
    expect(wrapper.text()).toContain("Security plugin 4.0.12 already fixes 3 of the 4.");
    expect(wrapper.text()).toContain("Shop 1");
    expect(wrapper.find("input").exists()).toBe(false);
    expect(wrapper.text()).not.toContain("Flaw 4");
    await button(wrapper, "Show 1 more").trigger("click");
    expect(wrapper.text()).toContain("Flaw 4");
    await button(wrapper, "Update Shopware").trigger("click");
    expect(wrapper.text()).not.toContain("Flaw 1");
  });

  it("groups many shops by version and finds one by name", async () => {
    const shops = [
      ...Array.from({ length: 7 }, (_, i) => shop(i + 1, "6.7.8.0")),
      ...Array.from({ length: 5 }, (_, i) => shop(i + 20, "6.7.10.0")),
      { ...shop(20, "6.7.10.0"), environmentId: 99, environmentName: "Staging" },
    ];
    const wrapper = render({ updates: [update({ shops })] });
    expect(button(wrapper, "6.7.8.0").text()).toContain("7 shops");
    expect(button(wrapper, "6.7.10.0").text()).toContain("5 shops");
    expect(wrapper.text()).toContain("Shop 5");
    expect(wrapper.text()).not.toContain("Shop 6");
    expect(wrapper.text()).not.toContain("Shop 21");
    await button(wrapper, "Show 2 more").trigger("click");
    expect(wrapper.text()).toContain("Shop 7");

    await wrapper.get("input").setValue("shop 21");
    expect(wrapper.text()).toContain("Shop 21");
    expect(wrapper.text()).not.toContain("6.7.8.0");
    await wrapper.get("input").setValue("nothing");
    expect(wrapper.text()).toContain("No shop matches.");
  });

  it("lists what the plugin fixes apart, and shops it can't check", async () => {
    const wrapper = render({
      protected: [
        {
          advisories: [{ id: "CVE-9", title: "Covered flaw", severity: "high" }],
          shops: [shop(1), { ...shop(1), environmentId: 2, environmentName: "Staging" }],
        },
      ],
      shopsWithoutPackages: 2,
    });
    expect(wrapper.text()).toContain("No open advisories where Shopmon could check");
    expect(wrapper.text()).toContain("2 environments don't report their Composer packages");
    await button(wrapper, "1 advisory in 2 environments").trigger("click");
    expect(wrapper.text()).toContain("Covered flaw");
  });
});
