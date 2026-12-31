import { config } from "@vue/test-utils";
import { createI18n } from "vue-i18n";
import { fullMessages } from "./test-locales";
import type { MessageSchema } from "./types/i18n";

const en = fullMessages("en");

export const testI18n = createI18n({
  legacy: false,
  locale: "en",
  fallbackLocale: "en",
  messages: { en } as Record<string, MessageSchema>,
  // Some locale messages intentionally contain HTML (rendered via v-html in
  // e.g. Docs.vue). Suppress vue-i18n's per-render HTML warning in tests.
  warnHtmlMessage: false,
});

export function setTestLocale(locale: string, messages?: MessageSchema) {
  if (messages) {
    testI18n.global.setLocaleMessage(locale, messages);
  }
  testI18n.global.locale.value = locale;
}

// jsdom does not implement HTMLDialogElement.showModal / .close.
// The `??=` reads the existing prototype method, which oxlint flags as an
// unbound-method reference; that read is intentional here (polyfill guard).
/* oxlint-disable typescript/unbound-method */
if (typeof HTMLDialogElement !== "undefined") {
  HTMLDialogElement.prototype.showModal ??= function () {
    this.setAttribute("open", "");
  };
  HTMLDialogElement.prototype.close ??= function () {
    this.removeAttribute("open");
  };
} else if (typeof HTMLElement !== "undefined") {
  // Fallback when jsdom exposes <dialog> as a generic HTMLElement
  //@ts-expect-error
  HTMLElement.prototype.showModal ??= function () {
    this.setAttribute("open", "");
  };
}
/* oxlint-enable typescript/unbound-method */

// Register i18n plugin globally for tests
config.global.plugins = config.global.plugins || [];
config.global.plugins.push(testI18n as any);

// Globally stub router-link/router-view to prevent Vue warnings.
// Components use both kebab-case (<router-link>) and PascalCase (<RouterLink>),
// and Vue resolves stub keys case-sensitively, so register every variant.
const routerLinkStub = {
  props: ["to"],
  template: "<a :href=\"typeof to === 'string' ? to : JSON.stringify(to)\"><slot /></a>",
};
const routerViewStub = {
  template: "<div><slot /></div>",
};
config.global.stubs = {
  "router-link": routerLinkStub,
  RouterLink: routerLinkStub,
  "router-view": routerViewStub,
  RouterView: routerViewStub,
};
