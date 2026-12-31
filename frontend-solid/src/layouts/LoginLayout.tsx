// Port of layouts/LoginLayout.vue. Prerendered at build time for /account/*.
import type { ParentProps } from "solid-js";

import { LayoutFooter, Logo, Notification } from "~/components/common";
import { Button } from "~/components/ui/button";
import { t } from "~/i18n";
import { darkMode, locale, toggleDarkMode, toggleLocale } from "~/state/preferences";

import IconMoon from "~icons/fa6-regular/moon";
import IconSun from "~icons/octicon/sun-16";

export default function LoginLayout(props: ParentProps) {
  return (
    <div class="flex min-h-svh flex-col">
      <div class="relative flex flex-1 items-center justify-center p-4">
        <div class="absolute right-2 top-2 flex items-center gap-2">
          <Button variant="ghost" size="icon" aria-label={t("nav.toggleTheme")} class="size-8" onClick={toggleDarkMode}>
            {darkMode() ? <IconMoon class="size-4" /> : <IconSun class="size-4" />}
          </Button>
          <button
            class="text-xs font-bold tracking-wide text-muted-foreground hover:text-foreground"
            type="button"
            onClick={toggleLocale}
          >
            {locale() === "en" ? "DE" : "EN"}
          </button>
        </div>

        <div class="w-full max-w-md">
          <a href="/">
            <Logo class="mx-auto mb-8 h-24 w-auto" />
          </a>
          <Notification />
          <main>{props.children}</main>
        </div>
      </div>
      <LayoutFooter />
    </div>
  );
}
