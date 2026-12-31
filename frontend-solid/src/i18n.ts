// Solid replacement for vue-i18n, built on @solid-primitives/i18n.
//
// It keeps the vue-i18n message syntax the locale files already use
// ({name} placeholders, "a | b" plurals, {'|'} literals), so en.json and
// de.json are shared unchanged. It also exports an `i18n.global.t` shim so the
// shared helpers in frontend/src/helpers keep working without edits.
import { flatten, translator } from "@solid-primitives/i18n";
import { createMemo, createRoot, createSignal } from "solid-js";

import de from "@/locales/de.json";
import en from "@/locales/en.json";

export type Locale = "en" | "de";
const LOCALE_STORAGE_KEY = "shopmon-locale";

const dictionaries = {
  en: flatten(en) as Record<string, unknown>,
  de: flatten(de) as Record<string, unknown>,
};

function initialLocale(): Locale {
  if (import.meta.env.SSR) return "en";
  const stored = localStorage.getItem(LOCALE_STORAGE_KEY);
  if (stored === "en" || stored === "de") return stored;
  return navigator.language.split("-")[0] === "de" ? "de" : "en";
}

type Params = Record<string, unknown>;

// Splits on "|" but not on the escaped {'|'} literal.
function splitPlural(message: string): string[] {
  return message.split(/\s*(?<!\{')\|(?!'\})\s*/);
}

function pickPlural(message: string, params?: Params): string {
  const choices = splitPlural(message);
  if (choices.length === 1) return message;
  const count = Number(params?.count ?? params?.n ?? 1);
  if (choices.length === 2) return choices[count === 1 ? 0 : 1];
  return choices[Math.min(Math.max(count, 0), 2)];
}

function interpolate(message: string, params?: Params): string {
  return message.replace(/\{\s*(?:'([^']*)'|(\w+))\s*\}/g, (_, literal, name) =>
    literal !== undefined ? literal : String(params?.[name] ?? ""),
  );
}

// Module-scope state: fine for this client-rendered app and for the build-time
// prerender (one render at a time). A server that renders concurrent requests
// would need this in a context provider instead.
const state = createRoot(() => {
  const [locale, setLocaleSignal] = createSignal<Locale>(initialLocale());
  const dict = createMemo(() => dictionaries[locale()]);
  const raw = translator(dict);
  return { locale, setLocaleSignal, raw };
});

export const locale = state.locale;

export function setLocale(next: Locale) {
  state.setLocaleSignal(next);
}

export function t(key: string, params?: Params): string {
  let message = state.raw(key as never) as unknown;
  if (typeof message !== "string") {
    message = dictionaries.en[key];
  }
  if (typeof message !== "string") return key;
  return interpolate(pickPlural(message, params), params);
}

// Shape-compatible with the vue-i18n instance the shared helpers import.
export const i18n = {
  global: {
    t,
    te: (key: string) => typeof dictionaries[state.locale()][key] === "string",
    get locale() {
      return state.locale();
    },
  },
};
