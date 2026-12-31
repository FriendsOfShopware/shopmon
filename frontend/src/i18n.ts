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
export type I18nSection = "admin" | "docs" | "privacy" | "imprint";

const sectionLoaders = import.meta.glob<{ default: Record<string, unknown> }>("./locales/*/*.json");
const requestedSections = new Set<I18nSection>();
const sectionLoads = new Map<string, Promise<void>>();

function loadSectionMessages(locale: string, section: I18nSection): Promise<void> {
  const key = `${locale}/${section}`;
  const loader = sectionLoaders[`./locales/${key}.json`];
  if (!loader) return Promise.resolve();
  let load = sectionLoads.get(key);
  if (!load) {
    load = loader().then((messages) => {
      i18n.global.mergeLocaleMessage(locale as AppLocale, messages.default as never);
    });
    load.catch(() => sectionLoads.delete(key));
    sectionLoads.set(key, load);
  }
  return load;
}

/** Loads the given message sections for the active locale. */
export async function loadI18nSections(sections: readonly I18nSection[]): Promise<void> {
  const locale = String((i18n.global.locale as unknown as Ref<AppLocale>).value);
  for (const section of sections) requestedSections.add(section);
  await Promise.all(sections.map((section) => loadSectionMessages(locale, section)));
}

export function isLocaleLoaded(locale: string): boolean {
  return loaded.has(locale);
}

/** Loads a locale's messages if needed, then makes it the active locale. */
export async function loadLocale(locale: string): Promise<void> {
  if (!loaded.has(locale) && locale in loaders) {
    const messages = await loaders[locale as keyof typeof loaders]();
    i18n.global.mergeLocaleMessage(locale as AppLocale, messages.default);
    loaded.add(locale);
  }
  // Sections the current pages already use, in the new locale too.
  await Promise.all([...requestedSections].map((section) => loadSectionMessages(locale, section)));
  if (loaded.has(locale)) {
    (i18n.global.locale as unknown as Ref<AppLocale>).value = locale as AppLocale;
  }
}
