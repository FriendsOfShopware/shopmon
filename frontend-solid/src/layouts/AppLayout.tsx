// Port of layouts/AppLayout.vue (signed-in branch): sidebar with navigation,
// organization switcher, shop list, user dropdown, and notification popover.
//
// vue-router's global beforeEach guard has no equivalent in @solidjs/router 2;
// the auth check runs here, in the layout every /app route shares.
import { Select } from "@kobalte/core/select";
import { useLocation, useNavigate } from "@solidjs/router";
import { createEffect, createMemo, createSignal, For, Loading, onSettled, Show, type ParentProps } from "solid-js";

import { getAccountOrganizations, setActiveOrganization, signOut, type AccountShop } from "@/api/generated";
import { clearAdminToken, setToken } from "@/helpers/api";
import { formatDateTime } from "@/helpers/formatter";
import {
  notificationReasons,
  translateNotificationMessage,
  translateNotificationTitle,
  translateReason,
} from "@/helpers/i18n";
import { LayoutFooter, Logo, Notification, StatusIcon } from "~/components/common";
import { Button } from "~/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "~/components/ui/overlays";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuItem,
  SidebarMenuLink,
  SidebarProvider,
  SidebarRail,
  SidebarSeparator,
  SidebarTrigger,
  sidebarMenuButtonVariants,
} from "~/components/ui/sidebar";
import { t } from "~/i18n";
import {
  accountEnvironments,
  accountShops,
  alerts,
  clearSession,
  fetchSession,
  ensureSession,
  session,
  setReturnUrl,
  useNotifications,
} from "~/state";
import { darkMode, locale, toggleDarkMode, toggleLocale } from "~/state/preferences";
import { shopHref } from "~/lib/links";

import IconMoon from "~icons/fa6-regular/moon";
import IconBell from "~icons/fa6-solid/bell";
import IconBuilding from "~icons/fa6-solid/building";
import IconChartLine from "~icons/fa6-solid/chart-line";
import IconCircleInfo from "~icons/fa6-solid/circle-info";
import IconCircleXmark from "~icons/fa6-solid/circle-xmark";
import IconEllipsis from "~icons/fa6-solid/ellipsis-vertical";
import IconFolder from "~icons/fa6-solid/folder";
import IconGear from "~icons/fa6-solid/gear";
import IconGlobe from "~icons/fa6-solid/globe";
import IconPlug from "~icons/fa6-solid/plug";
import IconPlus from "~icons/fa6-solid/plus";
import IconPowerOff from "~icons/fa6-solid/power-off";
import IconShield from "~icons/fa6-solid/shield-halved";
import IconTrash from "~icons/fa6-solid/trash";
import IconXmark from "~icons/fa6-solid/xmark";
import IconGithub from "~icons/fa-brands/github";
import IconSun from "~icons/octicon/sun-16";
import IconDashboard from "~icons/ri/dashboard-fill";

export default function AppLayout(props: ParentProps) {
  const navigate = useNavigate();
  const location = useLocation();

  // Auth guard. Reading `ready()` under <Loading> holds the shell until the
  // session request settles, like the awaited guard did in vue-router.
  const ready = createMemo(async () => {
    const current = await ensureSession();
    return current !== null;
  });
  // An effect's compute waits for the async memo, so this runs once the
  // session request has answered (onSettled here fired too early).
  createEffect(
    () => ready(),
    (signedIn) => {
      if (signedIn) return;
      setReturnUrl(location.pathname + location.search);
      navigate("/account/login", { replace: true });
    },
  );

  return (
    <Loading>
      <Show when={ready()}>
        <SignedInShell>{props.children}</SignedInShell>
      </Show>
    </Loading>
  );
}

function SignedInShell(props: ParentProps) {
  const navigate = useNavigate();
  const location = useLocation();
  const shops = accountShops.use();
  const environments = accountEnvironments.use();
  const notes = useNotifications();

  const navigation = createMemo(() => [
    { href: "/app/dashboard", label: t("nav.dashboard"), icon: IconDashboard },
    { href: "/app/shops", label: t("nav.myShops"), icon: IconFolder, active: "/app/shops" },
    { href: "/app/extensions", label: t("nav.myExtensions"), icon: IconPlug },
    { href: "/app/advisories", label: t("nav.advisories"), icon: IconShield, active: "/app/advisories" },
    { href: "/app/ecosystem", label: t("nav.ecosystem"), icon: IconChartLine },
    session()?.session.activeOrganizationId
      ? { href: "/app/organization", label: t("nav.myOrganization"), icon: IconBuilding, active: "/app/organization" }
      : { href: "/app/organizations", label: t("nav.myOrganization"), icon: IconBuilding, active: "/app/organization" },
  ]);

  const isActive = (item: { href: string; active?: string }) =>
    location.pathname === item.href || (!!item.active && location.pathname.startsWith(item.active));

  const envById = createMemo(() => new Map(environments().map((e) => [e.id, e])));
  const defaultEnv = (shop: AccountShop) =>
    shop.defaultEnvironmentId == null ? undefined : envById().get(shop.defaultEnvironmentId);

  const avatar = createMemo(async () => {
    const email = session()?.user.email;
    if (!email) return "https://api.dicebear.com/7.x/personas/svg?seed=default?d=identicon";
    const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(email));
    const seed = Array.from(new Uint8Array(hash), (b) => b.toString(16).padStart(2, "0")).join("");
    return `https://api.dicebear.com/7.x/personas/svg?seed=${seed}&d=identicon`;
  });

  async function logout() {
    try {
      await signOut();
    } catch {
      /* ignore network/server error on signout */
    } finally {
      setToken(null);
      clearAdminToken();
      clearSession();
      accountShops.reset();
      accountEnvironments.reset();
      navigate("/");
    }
  }

  return (
    <SidebarProvider>
      <Sidebar collapsible="icon">
        <SidebarHeader class="h-12 justify-center border-b py-0">
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuLink href="/" class="h-10 gap-2.5 hover:bg-transparent active:bg-transparent">
                <Logo class="size-7 shrink-0" />
                <span class="text-base font-bold tracking-tight">{t("common.appName")}</span>
              </SidebarMenuLink>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarHeader>

        <SidebarContent>
          <SidebarGroup class="py-2 group-data-[collapsible=icon]:hidden">
            <SidebarGroupContent>
              <OrganizationSwitcher />
            </SidebarGroupContent>
          </SidebarGroup>

          <SidebarSeparator class="group-data-[collapsible=icon]:hidden" />

          <SidebarGroup>
            <SidebarGroupLabel>{t("nav.navigation")}</SidebarGroupLabel>
            <SidebarGroupContent>
              <SidebarMenu>
                <For each={navigation()}>
                  {(item) => {
                    const Icon = item.icon;
                    return (
                      <SidebarMenuItem>
                        <SidebarMenuLink href={item.href} isActive={isActive(item)}>
                          <Icon />
                          <span>{item.label}</span>
                        </SidebarMenuLink>
                      </SidebarMenuItem>
                    );
                  }}
                </For>
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>

          <SidebarSeparator />

          <Show when={shops().length > 0}>
            <SidebarGroup>
              <SidebarGroupLabel>{t("nav.shops")}</SidebarGroupLabel>
              <SidebarGroupContent>
                <SidebarMenu>
                  <For each={shops()} keyed={(s) => s.id}>
                    {(shop) => (
                      <SidebarMenuItem>
                        <SidebarMenuLink href={shopHref(shop())}>
                          <Show when={defaultEnv(shop())?.favicon} fallback={<IconFolder class="opacity-40" />}>
                            {(favicon) => <img src={favicon()} alt="" class="size-4 rounded" />}
                          </Show>
                          <span class="truncate pr-4">{shop().name}</span>
                        </SidebarMenuLink>
                        <Show when={defaultEnv(shop())?.status}>
                          {(status) => (
                            <SidebarMenuBadge>
                              <StatusIcon status={status()} />
                            </SidebarMenuBadge>
                          )}
                        </Show>
                      </SidebarMenuItem>
                    )}
                  </For>
                </SidebarMenu>
              </SidebarGroupContent>
            </SidebarGroup>
          </Show>
        </SidebarContent>

        <SidebarFooter class="border-t">
          <SidebarMenu>
            <SidebarMenuItem>
              <DropdownMenu placement="top-start">
                <DropdownMenuTrigger
                  aria-label={t("nav.userMenu")}
                  class={sidebarMenuButtonVariants({
                    class:
                      "h-10 group-data-[collapsible=icon]:size-10! group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:justify-center",
                  })}
                >
                  <Loading fallback={<span class="size-7 shrink-0 rounded-full bg-primary" />}>
                    <img class="aspect-square h-7 w-7 shrink-0 rounded-full bg-primary object-cover" src={avatar()} alt="" />
                  </Loading>
                  <div class="flex min-w-0 flex-1 flex-col leading-tight group-data-[collapsible=icon]:hidden">
                    <span class="truncate text-sm font-medium">{session()?.user.name}</span>
                    <span class="truncate text-xs text-muted-foreground">{session()?.user.email}</span>
                  </div>
                  <IconEllipsis class="ml-auto size-3 text-muted-foreground group-data-[collapsible=icon]:hidden" />
                </DropdownMenuTrigger>
                <DropdownMenuContent class="w-56">
                  <DropdownMenuLabel class="font-normal">
                    <div class="flex flex-col gap-0.5">
                      <span class="text-sm font-medium">{session()?.user.name}</span>
                      <span class="text-xs text-muted-foreground">{session()?.user.email}</span>
                    </div>
                  </DropdownMenuLabel>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem onSelect={() => navigate("/app/settings")}>
                    <IconGear class="mr-2 size-3.5" />
                    {t("nav.settings")}
                  </DropdownMenuItem>
                  <DropdownMenuItem onSelect={toggleDarkMode}>
                    {darkMode() ? <IconMoon class="mr-2 size-3.5" /> : <IconSun class="mr-2 size-3.5" />}
                    {darkMode() ? t("common.lightMode") : t("common.darkMode")}
                  </DropdownMenuItem>
                  <DropdownMenuItem onSelect={toggleLocale}>
                    <IconGlobe class="mr-2 size-3.5" />
                    {locale() === "en" ? "Deutsch" : "English"}
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    onSelect={() => window.open("https://github.com/FriendsOfShopware/shopmon/", "_blank")}
                  >
                    <IconGithub class="mr-2 size-3.5" />
                    {t("home.openSourceGithub")}
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem class="text-destructive focus:text-destructive" onSelect={logout}>
                    <IconPowerOff class="mr-2 size-3.5" />
                    {t("nav.logout")}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarFooter>

        <SidebarRail />
      </Sidebar>

      <SidebarInset>
        <header class="sticky top-0 z-10 flex h-12 items-center justify-between border-b bg-background px-4">
          <div class="flex items-center gap-2">
            <SidebarTrigger class="-ml-1" />
          </div>
          <div class="flex items-center gap-1">
            <Popover placement="bottom-end">
              <PopoverTrigger
                class="relative inline-flex size-8 items-center justify-center rounded-md hover:bg-accent"
                onClick={() => notes.markAllRead()}
                aria-label={t("topBar.viewNotifications")}
              >
                <IconBell class="size-4" />
                <Show when={notes.unread() > 0}>
                  <span class="absolute right-0.5 top-0.5 flex size-3.5 items-center justify-center rounded-full bg-destructive text-[10px] font-bold text-white">
                    {notes.unread()}
                  </span>
                </Show>
              </PopoverTrigger>
              <PopoverContent class="w-80 max-w-[calc(100vw-2rem)] p-0">
                <div class="flex items-center justify-between border-b px-4 py-3 text-sm font-medium">
                  {t("topBar.notifications", { count: notes.notifications().length })}
                  <Show when={notes.notifications().length > 0}>
                    <Button variant="ghost" size="icon" class="size-6" onClick={() => notes.deleteAll()}>
                      <IconTrash class="size-3" />
                    </Button>
                  </Show>
                </div>
                <Show
                  when={notes.notifications().length > 0}
                  fallback={
                    <div class="px-4 py-6 text-center text-sm text-muted-foreground">
                      {t("notifications.notMuchGoingOn")}
                    </div>
                  }
                >
                  <div class="max-h-80 overflow-y-auto">
                    <For each={notes.notifications()} keyed={(n) => n.id}>
                      {(n) => (
                        <div class="group flex gap-2 border-b px-4 py-2.5 last:border-0 hover:bg-accent">
                          <div class="mt-0.5 shrink-0">
                            {n().level === "error" ? (
                              <IconCircleXmark class="size-4 text-destructive" />
                            ) : (
                              <IconCircleInfo class="size-4 text-info" />
                            )}
                          </div>
                          <div class="min-w-0 flex-1">
                            <div class="text-sm font-medium wrap-break-word">{translateNotificationTitle(n())}</div>
                            <div class="text-xs text-muted-foreground">{formatDateTime(n().createdAt)}</div>
                            <div class="text-[0.8125rem] leading-snug text-muted-foreground wrap-anywhere">
                              {translateNotificationMessage(n())}{" "}
                              <Show when={n().link}>
                                {(link) => (
                                  <a href={link().url} class="text-primary break-all">
                                    {link().label || t("topBar.more")}
                                  </a>
                                )}
                              </Show>
                            </div>
                            <Show when={notificationReasons(n()).length}>
                              <ul class="mt-1 space-y-0.5">
                                <For each={notificationReasons(n())}>
                                  {(reason) => (
                                    <li class="flex items-start gap-1.5 text-[0.75rem] leading-snug text-muted-foreground">
                                      <StatusIcon status={reason.level} class="mt-0.5 shrink-0" />
                                      <span class="break-words [overflow-wrap:anywhere]">{translateReason(reason)}</span>
                                    </li>
                                  )}
                                </For>
                              </ul>
                            </Show>
                          </div>
                          <button
                            type="button"
                            class="invisible shrink-0 rounded p-0.5 text-muted-foreground opacity-50 hover:opacity-100 group-hover:visible"
                            onClick={() => notes.remove(n().id)}
                          >
                            <IconXmark class="size-3" />
                          </button>
                        </div>
                      )}
                    </For>
                  </div>
                </Show>
              </PopoverContent>
            </Popover>
          </div>
        </header>

        <div class="flex flex-1 flex-col bg-background">
          <Notification />
          <div class="flex-1 p-4 lg:p-6">{props.children}</div>
          <LayoutFooter />
        </div>
      </SidebarInset>
    </SidebarProvider>
  );
}

interface Organization {
  id: string;
  name: string;
}

// Port of components/layout/OrganizationSwitcher.vue on Kobalte's Select.
function OrganizationSwitcher() {
  const navigate = useNavigate();
  const [organizations, setOrganizations] = createSignal<Organization[]>([]);
  onSettled(() => {
    void getAccountOrganizations().then(({ data }) => {
      if (data) setOrganizations(data as Organization[]);
    });
  });
  const current = () =>
    organizations().find((o) => o.id === session()?.session.activeOrganizationId) ?? null;

  return (
    <Select<Organization>
      options={organizations()}
      optionValue="id"
      optionTextValue="name"
      value={current()}
      placeholder="..."
      onChange={async (org) => {
        if (!org || org.id === current()?.id) return;
        const { error } = await setActiveOrganization({ body: { organizationId: org.id } });
        if (error) {
          alerts.error("Failed to switch organization. Check your membership and try again.");
          return;
        }
        await fetchSession(true);
        accountShops.reset();
        accountEnvironments.reset();
        void accountShops.fetch();
        void accountEnvironments.fetch();
      }}
      itemComponent={(p) => (
        <Select.Item
          item={p.item}
          class="relative flex w-full cursor-default items-center rounded-sm py-1.5 pr-8 pl-2 text-sm outline-hidden select-none data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground"
        >
          <Select.ItemLabel>{p.item.rawValue.name}</Select.ItemLabel>
        </Select.Item>
      )}
    >
      <Select.Trigger class="border-input flex h-8 w-full items-center justify-between gap-1.5 rounded-md border bg-transparent px-3 text-sm font-medium shadow-xs">
        <Select.Value<Organization>>{(state) => state.selectedOption()?.name}</Select.Value>
      </Select.Trigger>
      <Select.Portal>
        <Select.Content class="bg-popover text-popover-foreground z-50 min-w-[8rem] overflow-hidden rounded-md border p-1 shadow-md">
          <Select.Listbox />
          <div class="bg-border -mx-1 my-1 h-px" />
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-sm text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            onMouseDown={(e) => {
              e.preventDefault();
              navigate("/app/organizations/new");
            }}
          >
            <IconPlus class="size-3" />
            {t("organization.newOrganization")}
          </button>
        </Select.Content>
      </Select.Portal>
    </Select>
  );
}
