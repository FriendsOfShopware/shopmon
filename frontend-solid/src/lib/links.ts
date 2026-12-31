import type { AccountShop } from "@/api/generated";

export function shopHref(shop: AccountShop) {
  return shop.defaultEnvironmentId == null
    ? `/app/shops/${shop.id}/edit`
    : `/app/environments/${shop.defaultEnvironmentId}`;
}
