import type { DefineLocaleMessage } from "vue-i18n";
import type en from "../locales/en.json";
import type enAdmin from "../locales/en/admin.json";
import type enDocs from "../locales/en/docs.json";
import type enImprint from "../locales/en/imprint.json";
import type enPrivacy from "../locales/en/privacy.json";
import type { I18nSection } from "../i18n";
import type { Component } from "vue";

// Lazily loaded sections (see i18n.ts) are part of the schema too.
export type MessageSchema = typeof en &
  typeof enAdmin &
  typeof enDocs &
  typeof enImprint &
  typeof enPrivacy;

declare module "vue-i18n" {
  interface DefineLocaleMessage extends MessageSchema {}
}

declare module "vue" {
  interface ComponentCustomProperties {
    $t(key: string): string;
    $t(key: string, named: Record<string, unknown>): string;
    $t(key: string, list: unknown[]): string;
    $t(key: string, ...args: unknown[]): string;
  }
}

declare module "vue-router" {
  interface RouteMeta {
    titleKey?: string;
    /** Message sections the route needs, loaded before it renders. */
    i18nSections?: I18nSection[];
    icon?: Component;
  }
}
