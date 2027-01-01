<template>
  <SidebarProvider v-if="session">
    <MobileSidebarAutoClose />
    <Sidebar collapsible="icon">
      <!-- Logo + brand -->
      <SidebarHeader class="h-12 justify-center border-b py-0">
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton as-child class="h-10 hover:bg-transparent active:bg-transparent">
              <RouterLink :to="{ name: 'home' }" class="flex items-center gap-2.5">
                <Logo class="size-7 shrink-0" />
                <span class="text-base font-bold tracking-tight">{{ $t("common.appName") }}</span>
              </RouterLink>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>

      <SidebarContent>
        <!-- Org switcher -->
        <SidebarGroup class="py-2 group-data-[collapsible=icon]:hidden">
          <SidebarGroupContent>
            <OrganizationSwitcher />
          </SidebarGroupContent>
        </SidebarGroup>

        <SidebarSeparator class="group-data-[collapsible=icon]:hidden" />

        <!-- Main nav -->
        <SidebarGroup>
          <SidebarGroupLabel>{{ $t("nav.navigation") }}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem v-for="item in navigation" :key="item.route">
                <SidebarMenuButton as-child :is-active="isActive(item, $route)">
                  <RouterLink :to="{ name: item.route }">
                    <component
                      :is="$router.resolve({ name: item.route }).meta.icon"
                      v-if="$router.resolve({ name: item.route }).meta.icon"
                    />
                    <span>{{ $t($router.resolve({ name: item.route }).meta.titleKey ?? "") }}</span>
                  </RouterLink>
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>

        <SidebarSeparator />

        <!-- Shops -->
        <SidebarGroup v-if="shops.length > 0">
          <SidebarGroupLabel>{{ $t("nav.shops") }}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem v-for="shop in shops" :key="shop.id">
                <SidebarMenuButton as-child>
                  <RouterLink :to="shopLink(shop)">
                    <img
                      v-if="defaultEnvFavicon(shop)"
                      :src="defaultEnvFavicon(shop)!"
                      alt=""
                      class="size-4 rounded"
                    />
                    <icon-fa6-solid:folder v-else class="opacity-40" />
                    <span class="truncate pr-4">{{ shop.name }}</span>
                  </RouterLink>
                </SidebarMenuButton>
                <SidebarMenuBadge v-if="defaultEnvStatus(shop)"
                  ><StatusIcon :status="defaultEnvStatus(shop)!"
                /></SidebarMenuBadge>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>

      <!-- User menu in sidebar footer -->
      <SidebarFooter class="border-t">
        <SidebarMenu>
          <SidebarMenuItem>
            <DropdownMenu>
              <DropdownMenuTrigger as-child>
                <SidebarMenuButton
                  :aria-label="$t('nav.userMenu')"
                  class="h-10 group-data-[collapsible=icon]:size-10! group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:justify-center"
                >
                  <img
                    class="aspect-square h-7 w-7 shrink-0 rounded-full bg-primary object-cover"
                    :src="userAvatar"
                    alt=""
                  />
                  <div
                    class="flex min-w-0 flex-1 flex-col leading-tight group-data-[collapsible=icon]:hidden"
                  >
                    <span class="truncate text-sm font-medium">{{ session?.user.name }}</span>
                    <span class="truncate text-xs text-muted-foreground">{{
                      session?.user.email
                    }}</span>
                  </div>
                  <icon-fa6-solid:ellipsis-vertical
                    class="ml-auto size-3 text-muted-foreground group-data-[collapsible=icon]:hidden"
                  />
                </SidebarMenuButton>
              </DropdownMenuTrigger>
              <DropdownMenuContent side="top" align="start" class="w-56">
                <DropdownMenuLabel class="font-normal">
                  <div class="flex flex-col gap-0.5">
                    <span class="text-sm font-medium">{{ session?.user.name }}</span>
                    <span class="text-xs text-muted-foreground">{{ session?.user.email }}</span>
                  </div>
                </DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuItem @click="$router.push({ name: 'account.settings' })">
                  <icon-fa6-solid:gear class="mr-2 size-3.5" />
                  {{ $t("nav.settings") }}
                </DropdownMenuItem>
                <DropdownMenuItem @click="toggleDarkMode">
                  <icon-fa6-regular:moon v-if="darkMode" class="mr-2 size-3.5" />
                  <icon-octicon:sun-16 v-else class="mr-2 size-3.5" />
                  {{ darkMode ? $t("common.lightMode") : $t("common.darkMode") }}
                </DropdownMenuItem>
                <DropdownMenuItem @click="toggleLocale">
                  <icon-fa6-solid:globe class="mr-2 size-3.5" />
                  {{ String(locale) === "en" ? "Deutsch" : "English" }}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  as="a"
                  href="https://github.com/FriendsOfShopware/shopmon/"
                  target="_blank"
                >
                  <icon-fa-brands:github class="mr-2 size-3.5" />
                  {{ $t("home.openSourceGithub") }}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem class="text-destructive focus:text-destructive" @click="logout">
                  <icon-fa6-solid:power-off class="mr-2 size-3.5" />
                  {{ $t("nav.logout") }}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>

      <SidebarRail />
    </Sidebar>

    <SidebarInset>
      <!-- Top bar — minimal: trigger + breadcrumb area + notifications -->
      <header
        class="sticky top-0 z-10 flex h-12 items-center justify-between border-b bg-background px-4"
      >
        <div class="flex items-center gap-2">
          <SidebarTrigger class="-ml-1" />
        </div>

        <div class="flex items-center gap-1">
          <Button
            variant="ghost"
            size="icon"
            class="relative size-8"
            :aria-label="hasUnseenNews ? $t('whatsNew.hasNew') : $t('whatsNew.title')"
            :title="$t('whatsNew.title')"
            @click="openWhatsNew"
          >
            <icon-fa6-solid:bullhorn class="size-4" />
            <span
              v-if="hasUnseenNews"
              class="absolute right-1 top-1 size-2 rounded-full bg-primary ring-2 ring-background"
            />
          </Button>

          <!-- Notifications -->
          <Popover>
            <PopoverTrigger as-child>
              <Button
                variant="ghost"
                size="icon"
                class="relative size-8"
                @click="markAllRead"
                :aria-label="$t('topBar.viewNotifications')"
              >
                <icon-fa6-solid:bell class="size-4" />
                <span
                  v-if="unreadNotificationCount > 0"
                  class="absolute right-0.5 top-0.5 flex size-3.5 items-center justify-center rounded-full bg-destructive text-[10px] font-bold text-white"
                >
                  {{ unreadNotificationCount }}
                </span>
              </Button>
            </PopoverTrigger>
            <PopoverContent align="end" class="w-80 max-w-[calc(100vw-2rem)] p-0">
              <div class="flex items-center justify-between border-b px-4 py-3 text-sm font-medium">
                {{ $t("topBar.notifications", { count: notifications.length }) }}
                <Button
                  v-if="notifications.length > 0"
                  variant="ghost"
                  size="icon"
                  class="size-6"
                  @click="deleteAllNotifications"
                >
                  <icon-fa6-solid:trash class="size-3" />
                </Button>
              </div>

              <div v-if="notifications.length > 0" class="max-h-80 overflow-y-auto">
                <div
                  v-for="(notification, index) in notifications"
                  :key="index"
                  class="group flex gap-2 border-b px-4 py-2.5 last:border-0 hover:bg-accent"
                >
                  <div class="mt-0.5 shrink-0">
                    <icon-fa6-solid:circle-xmark
                      v-if="notification.level === 'error'"
                      class="size-4 text-destructive"
                    />
                    <icon-fa6-solid:circle-info v-else class="size-4 text-info" />
                  </div>
                  <div class="min-w-0 flex-1">
                    <div class="text-sm font-medium wrap-break-word">
                      {{ translateNotificationTitle(notification) }}
                    </div>
                    <div class="text-xs text-muted-foreground">
                      {{ formatDateTime(notification.createdAt) }}
                    </div>
                    <div class="text-[0.8125rem] leading-snug text-muted-foreground wrap-anywhere">
                      {{ translateNotificationMessage(notification) }}
                      <a
                        v-if="notification.link"
                        :href="notification.link.url"
                        class="text-primary break-all"
                      >
                        {{ notification.link.label || $t("topBar.more") }}
                      </a>
                    </div>
                    <ul v-if="notificationReasons(notification).length" class="mt-1 space-y-0.5">
                      <li
                        v-for="(reason, ri) in notificationReasons(notification)"
                        :key="ri"
                        class="flex items-start gap-1.5 text-[0.75rem] leading-snug text-muted-foreground"
                      >
                        <StatusIcon :status="reason.level" class="mt-0.5 shrink-0" />
                        <span class="break-words [overflow-wrap:anywhere]">{{
                          translateReason(reason)
                        }}</span>
                      </li>
                    </ul>
                  </div>
                  <button
                    type="button"
                    class="invisible shrink-0 rounded p-0.5 text-muted-foreground opacity-50 hover:opacity-100 group-hover:visible"
                    @click="deleteNotification(notification.id)"
                  >
                    <icon-fa6-solid:xmark class="size-3" />
                  </button>
                </div>
              </div>
              <div v-else class="px-4 py-6 text-center text-sm text-muted-foreground">
                {{ $t("notifications.notMuchGoingOn") }}
              </div>
            </PopoverContent>
          </Popover>
        </div>
      </header>

      <!-- Main content -->
      <main class="flex flex-1 flex-col bg-background">
        <ImpersonationBanner />
        <Notification />

        <div class="flex-1 p-4 lg:p-6">
          <RouterView />
        </div>

        <LayoutFooter />
      </main>
    </SidebarInset>
  </SidebarProvider>

  <div v-else class="flex min-h-screen flex-col bg-background">
    <header class="sticky top-0 z-20 border-b bg-background/80 backdrop-blur-md">
      <div class="mx-auto flex h-14 max-w-6xl items-center justify-between gap-4 px-4 sm:px-6">
        <div class="flex items-center gap-6">
          <RouterLink :to="{ name: 'home' }" class="flex items-center gap-2.5">
            <Logo class="size-7 shrink-0" />
            <span class="text-base font-bold tracking-tight">{{ $t("common.appName") }}</span>
          </RouterLink>
          <RouterLink
            :to="{ name: 'account.advisories.list' }"
            class="text-sm font-medium text-foreground transition-colors hover:text-primary"
          >
            {{ $t("nav.advisories") }}
          </RouterLink>
        </div>

        <div class="flex items-center gap-1 sm:gap-2">
          <Button as-child size="sm" variant="ghost">
            <RouterLink :to="{ name: 'account.login' }">
              {{ $t("nav.login") }}
            </RouterLink>
          </Button>
          <Button v-if="instanceConfig?.registrationEnabled !== false" as-child size="sm">
            <RouterLink :to="{ name: 'account.register' }">
              {{ $t("nav.register") }}
            </RouterLink>
          </Button>
          <Button
            variant="ghost"
            size="icon"
            :aria-label="$t('nav.toggleTheme')"
            class="size-8 text-muted-foreground hover:text-foreground"
            @click="toggleDarkMode"
          >
            <icon-fa6-regular:moon v-if="darkMode" class="size-4" />
            <icon-octicon:sun-16 v-else class="size-4" />
          </Button>
          <button
            class="px-1.5 text-xs font-bold tracking-wide text-muted-foreground hover:text-foreground"
            type="button"
            @click="toggleLocale"
          >
            {{ String(locale) === "en" ? "DE" : "EN" }}
          </button>
        </div>
      </div>
    </header>

    <main class="mx-auto flex w-full max-w-6xl flex-1 flex-col px-4 py-6 sm:px-6 lg:py-8">
      <Notification />
      <RouterView />
    </main>

    <LayoutFooter />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from "vue";
import { useRouter } from "vue-router";
import type { RouteLocationNormalizedLoaded } from "vue-router";

import ImpersonationBanner from "@/components/ImpersonationBanner.vue";
import Notification from "@/components/Notification.vue";
import LayoutFooter from "@/components/layout/LayoutFooter.vue";
import OrganizationSwitcher from "@/components/layout/OrganizationSwitcher.vue";
import MobileSidebarAutoClose from "@/components/layout/MobileSidebarAutoClose.vue";
import StatusIcon from "@/components/StatusIcon.vue";
import Logo from "@/components/Logo.vue";

import { useDarkMode } from "@/composables/useDarkMode";
import { useInstanceConfig } from "@/composables/useInstanceConfig";
import { useLocale } from "@/composables/useLocale";
import { useNotifications } from "@/composables/useNotifications";
import { useSession, clearSession } from "@/composables/useSession";
import {
  useAccountEnvironments,
  resetAccountEnvironments,
} from "@/composables/useAccountEnvironments";
import {
  useAccountShops,
  fetchAccountShops,
  resetAccountShops,
} from "@/composables/useAccountShops";
import { useWhatsNew } from "@/composables/useWhatsNew";
import { useEnvironmentLookup } from "@/composables/useEnvironmentLookup";
import { preloadRouteComponents } from "@/router";
import { clearAdminToken, setToken } from "@/helpers/api";
import { formatDateTime } from "@/helpers/formatter";
import {
  notificationReasons,
  translateNotificationMessage,
  translateNotificationTitle,
  translateReason,
} from "@/helpers/i18n";
import { signOut, type AccountShop } from "@/api/generated";

import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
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
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarSeparator,
  SidebarTrigger,
} from "@/components/ui/sidebar";

const router = useRouter();
const { session, activeOrganizationId } = useSession();
const { config: instanceConfig } = useInstanceConfig();
const environments = computed(() =>
  session.value ? useAccountEnvironments().environments.value : [],
);
const shops = computed(() => (session.value ? useAccountShops().shops.value : []));

watch(activeOrganizationId, () => {
  if (session.value) {
    void fetchAccountShops();
  }
});

function shopLink(shop: AccountShop) {
  // A shop without a default environment (e.g. its last environment was deleted)
  // has nowhere to point an environment link, so send the user to the shop itself.
  if (shop.defaultEnvironmentId == null) {
    return { name: "account.shops.edit", params: { shopId: shop.id } };
  }
  return {
    name: "account.environments.detail",
    params: { environmentId: shop.defaultEnvironmentId },
  };
}

const { defaultEnv } = useEnvironmentLookup(environments);

function defaultEnvFavicon(shop: AccountShop): string | null {
  return defaultEnv(shop)?.favicon ?? null;
}

function defaultEnvStatus(shop: AccountShop): string | null {
  return defaultEnv(shop)?.status ?? null;
}

const userAvatar = ref("https://api.dicebear.com/7.x/personas/svg?seed=default?d=identicon");

watch(
  () => session.value?.user.email,
  (email) => {
    if (!email) return;
    try {
      crypto.subtle.digest("SHA-256", new TextEncoder().encode(email)).then((hash) => {
        const seed = Array.from(new Uint8Array(hash))
          .map((b) => b.toString(16).padStart(2, "0"))
          .join("");
        userAvatar.value = `https://api.dicebear.com/7.x/personas/svg?seed=${seed}&d=identicon`;
      });
    } catch {
      // Silent fallback
    }
  },
  { immediate: true },
);

const {
  notifications,
  unreadNotificationCount,
  markAllRead,
  deleteAllNotifications,
  deleteNotification,
} = useNotifications();
const { hasUnseen: hasUnseenNews, load: loadWhatsNew, open: openWhatsNew } = useWhatsNew();
const { darkMode, toggleDarkMode } = useDarkMode();
const { locale, toggleLocale } = useLocale();

const navigation = computed(() => [
  { route: "account.dashboard" },
  { route: "account.shop.list", active: "shop" },
  { route: "account.extension.list" },
  { route: "account.advisories.list", active: "advisories" },
  { route: "account.ecosystem" },
  ...(activeOrganizationId.value
    ? [
        {
          route: "account.organizations.detail",
          active: "organizations",
        },
      ]
    : [{ route: "account.organizations.list", active: "organizations" }]),
]);

// Once the page is idle, fetch the code of the pages the sidebar links to (and
// of the shops' environment pages), so clicking a link doesn't wait a round
// trip for its chunk.
onMounted(() => {
  const idle = window.requestIdleCallback ?? ((cb: () => void) => setTimeout(cb, 1500));
  idle(() => {
    if (session.value) void loadWhatsNew();
  });
  // Respect data saver; prefetching is only a head start.
  const connection = (navigator as Navigator & { connection?: { saveData?: boolean } }).connection;
  if (connection?.saveData) return;
  idle(() => {
    for (const item of navigation.value) {
      // Ecosystem pulls in Chart.js (~65 KB gzipped); load it on demand.
      if (item.route === "account.ecosystem") continue;
      preloadRouteComponents(router.resolve({ name: item.route }));
    }
    preloadRouteComponents(
      router.resolve({ name: "account.environments.detail", params: { environmentId: 0 } }),
    );
  });
});

function isActive(item: { route: string; active?: string }, $route: RouteLocationNormalizedLoaded) {
  if (item.route === $route.name) return true;
  return !!(
    $route.name &&
    typeof $route.name === "string" &&
    item.active &&
    $route.name.match(item.active)
  );
}

async function logout() {
  try {
    await signOut();
  } catch {
    /* ignore network/server error on signout */
  } finally {
    setToken(null);
    clearAdminToken();
    clearSession();
    resetAccountShops();
    resetAccountEnvironments();
    router.push({ name: "home" });
  }
}
</script>
