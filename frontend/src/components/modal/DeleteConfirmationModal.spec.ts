import { afterEach, beforeAll, describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { fullMessages } from "@/test-locales";

const de = fullMessages("de");
import { setTestLocale, testI18n } from "@/test-setup";
import DeleteConfirmationModal from "./DeleteConfirmationModal.vue";

describe("DeleteConfirmationModal", () => {
  const payloads = [
    '<img src=x onerror="alert(document.domain)">',
    '<svg onload="alert(document.domain)"></svg>',
    "</p><script>alert(document.domain)</script><p>",
    'Shop & Co. <b>"quoted"</b> {name}',
  ];

  beforeAll(() => {
    setTestLocale("de", de);
    setTestLocale("en");
  });

  afterEach(() => {
    setTestLocale("en");
  });

  describe.each(["en", "de"])("%s", (locale) => {
    it.each(payloads)("renders the entity name as literal text: %s", (entityName) => {
      setTestLocale(locale);
      const wrapper = mount(DeleteConfirmationModal, {
        props: { show: true, title: "Delete entity", entityName },
        global: {
          stubs: {
            Dialog: { template: "<div><slot /></div>" },
            DialogContent: { template: "<div><slot /></div>" },
            DialogHeader: { template: "<div><slot /></div>" },
            DialogTitle: { template: "<h2><slot /></h2>" },
            DialogDescription: { template: "<div><slot /></div>" },
            DialogFooter: { template: "<div><slot /></div>" },
          },
        },
      });

      const paragraphs = wrapper.findAll("p");
      expect(paragraphs[0]!.text()).toBe(
        testI18n.global.t("deleteModal.confirmText", { name: entityName }),
      );
      expect(paragraphs[0]!.text()).toContain(entityName);
      // No elements may be created from the name, even if jsdom does not execute handlers.
      expect(paragraphs[0]!.element.children).toHaveLength(0);
      expect(wrapper.find("img, script, [onerror], [onload]").exists()).toBe(false);
      expect(paragraphs[1]!.text()).toBe(testI18n.global.t("deleteModal.consequence"));
      wrapper.unmount();
    });
  });
});
