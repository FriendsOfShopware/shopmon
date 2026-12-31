// Full message catalogs for tests: the core file plus every lazy section
// (src/locales/<locale>/*.json), which the app loads per route.
import type { MessageSchema } from "./types/i18n";

const files = import.meta.glob<{ default: Record<string, unknown> }>("./locales/**/*.json", {
  eager: true,
});

export function fullMessages(locale: "en" | "de"): MessageSchema {
  const messages: Record<string, unknown> = { ...files[`./locales/${locale}.json`].default };
  for (const [path, file] of Object.entries(files)) {
    if (path.startsWith(`./locales/${locale}/`)) Object.assign(messages, file.default);
  }
  return messages as MessageSchema;
}
