import type { Ref } from "vue";
import { createI18n } from "vue-i18n";
import en from "./locales/en.json";

const LOCALE_STORAGE_KEY = "shopmon-locale";

export type AppLocale = "en" | "de";

// Only English ships in the entry chunk (it is also the fallback). German, the
// other 28 KB gzipped, loads on demand; the built HTML preloads it for
// visitors who chose German so it doesn't add a round trip (see vite.config.ts).
const loaders: Record<Exclude<AppLocale, "en">, () => Promise<{ default: typeof en }>> = {
  de: () => import("./locales/de.json"),
};

function getInitialLocale(): AppLocale {
  if (import.meta.env.SSR) {
    return "en";
  }
  const stored = localStorage.getItem(LOCALE_STORAGE_KEY);
  if (stored === "en" || stored === "de") {
    return stored;
  }
  const browserLang = navigator.language.split("-")[0];
  return browserLang === "de" ? "de" : "en";
}

export const initialLocale = getInitialLocale();

export const i18n = createI18n<[typeof en], AppLocale>({
  legacy: false,
  // Switched to the initial locale by loadLocale() once its messages are in.
  locale: "en",
  fallbackLocale: "en",
  messages: { en } as Record<AppLocale, typeof en>,
});

const loaded = new Set<string>(["en"]);

// Messages for rarely visited areas (admin, docs, legal pages) live in
// src/locales/<locale>/<section>.json and load with the route that needs them
// (route meta `i18nSections`, see the router guard), so they stay out of the
// entry chunk.
export type I18nSection = "admin" | "docs" | "onboarding" | "privacy" | "imprint";

const sectionLoaders = import.meta.glob<{ default: Record<string, unknown> }>("./locales/*/*.json");
const requestedSections = new Set<I18nSection>();
const sectionLoads = new Map<string, Promise<void>>();
const loadedSections = new Set<string>();

function loadSectionMessages(locale: string, section: I18nSection): Promise<void> {
  const key = `${locale}/${section}`;
  const loader = sectionLoaders[`./locales/${key}.json`];
  if (!loader) {
    loadedSections.add(key);
    return Promise.resolve();
  }
  let load = sectionLoads.get(key);
  if (!load) {
    load = loader().then((messages) => {
      i18n.global.mergeLocaleMessage(locale as AppLocale, messages.default as never);
      loadedSections.add(key);
    });
    load.catch(() => sectionLoads.delete(key));
    sectionLoads.set(key, load);
  }
  return load;
}

function missingSections(locale: string): I18nSection[] {
  return [...requestedSections].filter((section) => !loadedSections.has(`${locale}/${section}`));
}

/** Loads the given message sections for the active locale. */
export async function loadI18nSections(sections: readonly I18nSection[]): Promise<void> {
  const locale = String((i18n.global.locale as unknown as Ref<AppLocale>).value);
  for (const section of sections) requestedSections.add(section);
  await Promise.all(sections.map((section) => loadSectionMessages(locale, section)));
}

/** True when a switch to `locale` can happen at once: its core messages and
 * every section the app has used are loaded. */
export function isLocaleLoaded(locale: string): boolean {
  return loaded.has(locale) && missingSections(locale).length === 0;
}

/** Loads a locale's messages if needed, then makes it the active locale. */
export async function loadLocale(locale: string): Promise<void> {
  if (!loaded.has(locale) && locale in loaders) {
    const messages = await loaders[locale as keyof typeof loaders]();
    i18n.global.mergeLocaleMessage(locale as AppLocale, messages.default);
    loaded.add(locale);
  }
  // Sections the app already uses, in the new locale too. Repeats while a
  // navigation during the download asks for more, so the switch never shows
  // raw keys.
  for (let missing = missingSections(locale); missing.length > 0;) {
    await Promise.all(missing.map((section) => loadSectionMessages(locale, section)));
    missing = missingSections(locale);
  }
  if (loaded.has(locale)) {
    (i18n.global.locale as unknown as Ref<AppLocale>).value = locale as AppLocale;
  }
}
