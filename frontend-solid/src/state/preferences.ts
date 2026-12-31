// Dark mode and locale, ported from useDarkMode / useLocale.
import { createSignal } from "solid-js";

import { updateAccountMe } from "@/api/generated";
import { getToken } from "@/helpers/api";
import { locale, setLocale as setI18nLocale, type Locale } from "~/i18n";
import { alerts } from "~/state";

const DARK_MODE_KEY = "shopmon-dark-mode";

function applyDark(dark: boolean) {
  document.documentElement.classList.toggle("dark", dark);
}

function initialDark(): boolean {
  if (import.meta.env.SSR) return false;
  const stored = localStorage.getItem(DARK_MODE_KEY);
  return stored !== null ? stored === "true" : matchMedia("(prefers-color-scheme: dark)").matches;
}

const [darkMode, setDarkMode] = createSignal(initialDark());

if (!import.meta.env.SSR) {
  applyDark(darkMode());
  matchMedia("(prefers-color-scheme: dark)").addEventListener("change", (e) => {
    if (localStorage.getItem(DARK_MODE_KEY) === null) {
      setDarkMode(e.matches);
      applyDark(e.matches);
    }
  });
}

export { darkMode };

export function toggleDarkMode() {
  const next = !darkMode();
  setDarkMode(next);
  localStorage.setItem(DARK_MODE_KEY, String(next));
  applyDark(next);
}

export { locale };

export function setLocale(lang: Locale, persist = true) {
  setI18nLocale(lang);
  if (import.meta.env.SSR) return;
  localStorage.setItem("shopmon-locale", lang);
  document.documentElement.lang = lang;
  if (persist && getToken()) {
    void updateAccountMe({ body: { locale: lang } }).then(({ error }) => {
      if (error) {
        alerts.error(
          "Browser language changed, but email language could not be saved. Please select the language again to retry.",
        );
      }
    });
  }
}

export function toggleLocale() {
  setLocale(locale() === "en" ? "de" : "en");
}
