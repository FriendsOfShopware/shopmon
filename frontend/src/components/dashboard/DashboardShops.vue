<template>
  <div class="@container">
    <div class="grid gap-4 @lg:grid-cols-2 @4xl:grid-cols-3 @6xl:grid-cols-4">
      <RouterLink
        v-for="shop in shops"
        :key="shop.id"
        :to="shopLink(shop)"
        class="group relative flex items-start gap-3 rounded-xl border bg-card p-4 shadow-sm transition-all duration-200 hover:border-primary/30 hover:shadow-md"
      >
        <div class="flex size-10 shrink-0 items-center justify-center rounded-lg border bg-muted">
          <img
            v-if="defaultEnv(shop)?.favicon"
            :src="defaultEnv(shop)!.favicon!"
            alt=""
            class="size-5 rounded"
          />
          <icon-fa6-solid:folder v-else class="size-4 text-muted-foreground/50" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <span
              class="truncate font-semibold leading-tight transition-colors group-hover:text-primary"
              >{{ shop.name }}</span
            >
            <StatusIcon v-if="defaultEnv(shop)" :status="defaultEnv(shop)!.status" />
          </div>
          <div class="mt-1.5 flex items-center gap-2">
            <Badge v-if="defaultEnv(shop)" variant="secondary" class="font-mono text-xs">
              {{ defaultEnv(shop)!.shopwareVersion }}
            </Badge>
            <span v-if="envCount(shop) > 1" class="text-xs text-muted-foreground">
              {{ $t("shop.envCount", { count: envCount(shop) }) }}
            </span>
          </div>
        </div>
      </RouterLink>
    </div>
  </div>
</template>

<script setup lang="ts">
import { RouterLink } from "vue-router";
import type { AccountEnvironment, AccountShop } from "@/api/generated";
import StatusIcon from "@/components/StatusIcon.vue";
import { Badge } from "@/components/ui/badge";

defineProps<{
  shops: AccountShop[];
  defaultEnv: (shop: AccountShop) => AccountEnvironment | undefined;
  envCount: (shop: AccountShop) => number;
}>();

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
</script>
