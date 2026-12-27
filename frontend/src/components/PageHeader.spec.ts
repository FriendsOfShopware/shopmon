import { describe, expect, it } from "vite-plus/test";
import { mount } from "@vue/test-utils";
import PageHeader from "./PageHeader.vue";

describe("PageHeader", () => {
  it("renders title without description when neither prop nor slot is provided", () => {
    const wrapper = mount(PageHeader, {
      props: { title: "Users" },
    });

    expect(wrapper.find("h1").text()).toBe("Users");
    expect(wrapper.find("p").exists()).toBe(false);
  });

  it("renders the description prop when no description slot is provided", () => {
    const wrapper = mount(PageHeader, {
      props: {
        title: "Advisories",
        description: "Known security advisories",
      },
    });

    expect(wrapper.find("p").text()).toBe("Known security advisories");
  });

  it("renders the description slot when provided", () => {
    const wrapper = mount(PageHeader, {
      props: { title: "Alice" },
      slots: {
        description: '<span data-testid="email">alice@example.com</span>',
      },
    });

    expect(wrapper.find('[data-testid="email"]').text()).toBe("alice@example.com");
    expect(wrapper.find("p").exists()).toBe(false);
  });

  it("prefers the description slot over the description prop when both are supplied", () => {
    const wrapper = mount(PageHeader, {
      props: {
        title: "Alice",
        description: "Fallback description",
      },
      slots: {
        description: '<span data-testid="custom-desc">Custom description</span>',
      },
    });

    expect(wrapper.find('[data-testid="custom-desc"]').text()).toBe("Custom description");
    expect(wrapper.text()).not.toContain("Fallback description");
    expect(wrapper.find("p").exists()).toBe(false);
  });

  it("renders default slot content", () => {
    const wrapper = mount(PageHeader, {
      props: { title: "Shops" },
      slots: {
        default: "<button>Add Shop</button>",
      },
    });

    expect(wrapper.find("button").text()).toBe("Add Shop");
  });
});
