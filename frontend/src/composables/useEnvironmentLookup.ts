import { computed, type Ref } from "vue";
import type { AccountEnvironment, AccountShop } from "@/api/generated";

/**
 * Indexes environments once per change, so per-shop lookups in templates are
 * constant time. Searching the array for every shop on every render made large
 * shop lists quadratic (seconds of CPU for 1,000 shops).
 */
export function useEnvironmentLookup(environments: Ref<AccountEnvironment[]>) {
  const byId = computed(() => new Map(environments.value.map((env) => [env.id, env])));
  const countByShop = computed(() => {
    const counts = new Map<number, number>();
    for (const env of environments.value) {
      if (env.shopId != null) counts.set(env.shopId, (counts.get(env.shopId) ?? 0) + 1);
    }
    return counts;
  });

  function defaultEnv(shop: AccountShop): AccountEnvironment | undefined {
    return shop.defaultEnvironmentId == null
      ? undefined
      : byId.value.get(shop.defaultEnvironmentId);
  }

  function envCount(shop: AccountShop): number {
    return countByShop.value.get(shop.id) ?? 0;
  }

  return { byId, defaultEnv, envCount };
}
