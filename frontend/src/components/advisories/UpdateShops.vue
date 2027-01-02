<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink } from "vue-router";
import type { AdvisoryUpdateShop } from "@/api/generated";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

// A short list fits as it is. A longer one is grouped by installed version.
const MAX_PLAIN = 10;
const MAX_NAMES = 5;

const props = defineProps<{
  title: string;
  shops: AdvisoryUpdateShop[];
  /** Count environments instead of shops. */
  countEnvironments?: boolean;
}>();

const search = ref("");
const grouped = computed(() => props.shops.length > MAX_PLAIN);

const groups = computed(() => {
  const query = search.value.trim().toLowerCase();
  const byVersion = new Map<string, AdvisoryUpdateShop[]>();
  for (const shop of props.shops) {
    if (query && !`${shop.shopName} ${shop.environmentName}`.toLowerCase().includes(query)) {
      continue;
    }
    const version = displayVersion(shop);
    byVersion.set(version, [...(byVersion.get(version) ?? []), shop]);
  }
  return [...byVersion].map(([version, shops]) => {
    const all = query !== "" || unfolded.value.has(version);
    return {
      version,
      count: props.countEnvironments ? shops.length : countShops(shops),
      open: query !== "" || opened.value.has(version),
      shops: all ? shops : shops.slice(0, MAX_NAMES),
      hidden: all ? 0 : Math.max(0, shops.length - MAX_NAMES),
    };
  });
});

const opened = ref(new Set(props.shops.slice(0, 1).map(displayVersion)));
const unfolded = ref(new Set<string>());

function toggle(version: string) {
  if (!opened.value.delete(version)) opened.value.add(version);
}

function displayVersion(shop: AdvisoryUpdateShop): string {
  return shop.installedVersion.replace(/^v/, "");
}

/** A shop with several environments is still one shop. */
function countShops(shops: AdvisoryUpdateShop[]): number {
  return new Set(shops.map((shop) => shop.shopId)).size;
}

function link(shop: AdvisoryUpdateShop) {
  return {
    name: "account.environments.detail.checks",
    params: { environmentId: shop.environmentId },
  };
}
</script>

<template>
  <div>
    <h3 class="mb-2 text-xs text-muted-foreground">
      {{ grouped ? $t("advisories.updates.byVersion", { title }) : title }}
    </h3>

    <ul v-if="!grouped" class="space-y-1.5">
      <li v-for="shop in shops" :key="shop.environmentId" class="flex items-baseline gap-3">
        <RouterLink :to="link(shop)" class="min-w-0 break-words text-primary hover:underline">
          {{ shop.shopName }}
          <span class="text-muted-foreground">{{ shop.environmentName }}</span>
        </RouterLink>
        <span class="ml-auto shrink-0 text-muted-foreground tabular-nums">{{
          displayVersion(shop)
        }}</span>
      </li>
    </ul>

    <template v-else>
      <div class="relative mb-2">
        <icon-fa6-solid:magnifying-glass
          class="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-muted-foreground"
        />
        <Input
          v-model="search"
          type="search"
          :aria-label="$t('advisories.updates.findShop')"
          :placeholder="$t('advisories.updates.findShop')"
          class="h-9 pl-9"
        />
      </div>
      <p v-if="groups.length === 0" role="status" class="text-muted-foreground">
        {{ $t("advisories.updates.noShopFound") }}
      </p>
      <ul v-else class="divide-y rounded-lg border">
        <li v-for="group in groups" :key="group.version">
          <button
            type="button"
            class="flex w-full cursor-pointer items-center gap-3 rounded-lg px-3 py-2.5 text-left hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            :aria-expanded="group.open"
            @click="toggle(group.version)"
          >
            <span class="font-medium tabular-nums">{{ group.version }}</span>
            <span class="ml-auto text-muted-foreground">{{
              $t(
                `advisories.updates.${countEnvironments ? "environments" : "shops"}`,
                { count: group.count },
                group.count,
              )
            }}</span>
            <icon-fa6-solid:chevron-right
              class="size-2.5 text-muted-foreground transition-transform"
              :class="{ 'rotate-90': group.open }"
            />
          </button>
          <ul v-if="group.open" class="space-y-1.5 px-3 pt-1 pb-3">
            <li v-for="shop in group.shops" :key="shop.environmentId">
              <RouterLink :to="link(shop)" class="break-words text-primary hover:underline">
                {{ shop.shopName }}
                <span class="text-muted-foreground">{{ shop.environmentName }}</span>
              </RouterLink>
            </li>
            <li v-if="group.hidden > 0">
              <Button
                variant="ghost"
                size="sm"
                class="-ml-3 text-muted-foreground"
                @click="unfolded.add(group.version)"
              >
                {{ $t("advisories.updates.showMore", { count: group.hidden }) }}
              </Button>
            </li>
          </ul>
        </li>
      </ul>
    </template>
  </div>
</template>
