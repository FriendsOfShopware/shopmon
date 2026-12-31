// Ports of small shared Vue components: Logo, StatusIcon, PageHeader,
import type { JSX } from "@solidjs/web";
// EmptyState, PasswordInput, Notification (alert toast) and LayoutFooter.
import { createSignal, Show, type Component, type ParentProps } from "solid-js";
import { Dynamic } from "@solidjs/web";

import { cn } from "@/lib/utils";
import { t } from "~/i18n";
import { alerts, session } from "~/state";
import { Input } from "./ui/primitives";

import IconCircle from "~icons/fa6-regular/circle";
import IconCircleCheck from "~icons/fa6-solid/circle-check";
import IconCircleInfo from "~icons/fa6-solid/circle-info";
import IconCircleXmark from "~icons/fa6-solid/circle-xmark";
import IconEye from "~icons/fa6-solid/eye";
import IconEyeSlash from "~icons/fa6-solid/eye-slash";
import IconXmark from "~icons/fa6-solid/xmark";
import IconGithub from "~icons/mdi/github";

export const Logo = (props: { class?: string }) => (
  <img src="/shopmon-logo.svg" alt="Shopmon" class={props.class} />
);

function statusIcon(status: string) {
  switch (status) {
    case "red":
    case "inactive":
      return IconCircleXmark;
    case "yellow":
      return IconCircleInfo;
    case "not installed":
      return IconCircle;
    default:
      return IconCircleCheck;
  }
}

function statusClass(status: string) {
  switch (status) {
    case "red":
      return "text-destructive";
    case "yellow":
      return "text-warning";
    case "inactive":
    case "not installed":
      return "text-muted-foreground";
    default:
      return "text-success";
  }
}

export const StatusIcon = (props: { status: string; class?: string }) => (
  <Dynamic
    component={statusIcon(props.status)}
    class={cn("size-4", statusClass(props.status), props.class)}
  />
);

export const PageHeader = (props: ParentProps<{ title: string; description?: string }>) => (
  <div class="flex items-center justify-between">
    <div>
      <h1 class="text-2xl font-bold tracking-tight">{props.title}</h1>
      <Show when={props.description}>
        <p class="mt-1 text-muted-foreground">{props.description}</p>
      </Show>
    </div>
    {props.children}
  </div>
);

export const EmptyState = (
  props: ParentProps<{ icon: Component<{ class?: string }>; title: string; description?: string }>,
) => (
  <div class="flex flex-col items-center gap-4 rounded-xl border border-dashed py-16 text-center">
    <div class="flex size-14 items-center justify-center rounded-2xl bg-primary/10">
      <Dynamic component={props.icon} class="size-6 text-primary" />
    </div>
    <h2 class="text-xl font-semibold">{props.title}</h2>
    <Show when={props.description}>
      <p class="max-w-md text-muted-foreground">{props.description}</p>
    </Show>
    {props.children}
  </div>
);

export function PasswordInput(props: JSX.InputHTMLAttributes<HTMLInputElement>) {
  const [visible, setVisible] = createSignal(false);
  return (
    <div class="relative">
      <Input {...props} type={visible() ? "text" : "password"} class="pr-10" />
      <button
        type="button"
        aria-label={visible() ? t("auth.hidePassword") : t("auth.showPassword")}
        aria-pressed={visible() ? "true" : "false"}
        class="absolute inset-y-0 right-0 flex items-center pr-3 text-muted-foreground opacity-50 transition-opacity hover:opacity-100"
        onClick={() => setVisible((v) => !v)}
      >
        {visible() ? <IconEyeSlash class="size-3.5" /> : <IconEye class="size-3.5" />}
      </button>
    </div>
  );
}

const variantColor: Record<string, string> = {
  error: "text-destructive",
  warning: "text-warning",
  info: "text-info",
  success: "text-success",
};

const variantBorder: Record<string, string> = {
  error: "border-destructive/30",
  warning: "border-warning/30",
  info: "border-info/30",
  success: "border-success/30",
};

export function Notification() {
  return (
    <div class="fixed right-0 top-3 z-20 flex max-w-sm overflow-hidden">
      <Show when={alerts.alert()}>
        {(alert) => (
          <div
            class={[
              "relative mr-3 mb-4 flex w-screen gap-3 rounded-xl border bg-card p-4 shadow-lg animate-in slide-in-from-right duration-200",
              variantBorder[alert().type],
            ]}
          >
            <button
              aria-label={t("common.close")}
              class="absolute right-2 top-2 flex size-6 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
              type="button"
              onClick={() => alerts.clear()}
            >
              <IconXmark aria-hidden="true" />
            </button>
            <div class={["mt-0.5 shrink-0", variantColor[alert().type]]}>
              {alert().type === "error" ? (
                <IconCircleXmark class="size-4" />
              ) : alert().type === "success" ? (
                <IconCircleCheck class="size-4" />
              ) : (
                <IconCircleInfo class="size-4" />
              )}
            </div>
            <div class="flex-1">
              <div class={["font-semibold", variantColor[alert().type]]}>{alert().title}</div>
              {alert().message}
            </div>
          </div>
        )}
      </Show>
    </div>
  );
}

// The "What's new" modal is out of scope for the prototype; the button is kept.
export const LayoutFooter = () => (
  <footer class="mt-auto border-t">
    <div class="mx-auto flex max-w-6xl items-center justify-between gap-4 px-6 py-5 max-sm:flex-col max-sm:text-center">
      <div class="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Logo class="size-4" />
        <span>Shopmon</span>
        <span class="text-border">·</span>
        <span>{t("footer.tagline")}</span>
      </div>
      <nav class="flex items-center gap-4 text-xs">
        <Show
          when={session()}
          fallback={
            <a href="/app/advisories" class="text-muted-foreground transition-colors hover:text-foreground">
              {t("nav.advisories")}
            </a>
          }
        >
          <button type="button" class="text-muted-foreground transition-colors hover:text-foreground">
            {t("footer.whatsNew")}
          </button>
        </Show>
        <a href="/privacy" class="text-muted-foreground transition-colors hover:text-foreground">
          {t("footer.privacy")}
        </a>
        <a href="/imprint" class="text-muted-foreground transition-colors hover:text-foreground">
          {t("footer.legalNotice")}
        </a>
        <a
          href="https://github.com/FriendsOfShopware/shopmon/"
          target="_blank"
          rel="noopener"
          aria-label="GitHub"
          class="text-muted-foreground transition-colors hover:text-foreground"
        >
          <IconGithub class="size-4" />
        </a>
      </nav>
    </div>
  </footer>
);
