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

export function isLocaleLoaded(locale: string): boolean {
  return loaded.has(locale);
}

/** Loads a locale's messages if needed, then makes it the active locale. */
export async function loadLocale(locale: string): Promise<void> {
  if (!loaded.has(locale) && locale in loaders) {
    const messages = await loaders[locale as keyof typeof loaders]();
    i18n.global.setLocaleMessage(locale as AppLocale, messages.default);
    loaded.add(locale);
  }
  if (loaded.has(locale)) {
    (i18n.global.locale as unknown as Ref<AppLocale>).value = locale as AppLocale;
  }
}
