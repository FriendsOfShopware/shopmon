// Port of views/shop/ListShops.vue. The fetch becomes an async memo; <Loading>
// replaces the `v-if="!loading"` flag.
import { useNavigate } from "@solidjs/router";
import { createMemo, For, Loading, Show } from "solid-js";

import { getAccountShops, type AccountShop } from "@/api/generated";
import { EmptyState, PageHeader, StatusIcon } from "~/components/common";
import { Button, ButtonLink } from "~/components/ui/button";
import { Badge } from "~/components/ui/primitives";
import { t } from "~/i18n";
import { shopHref } from "~/lib/links";
import { accountEnvironments } from "~/state";

import IconFolder from "~icons/fa6-solid/folder";
import IconFolderPlus from "~icons/fa6-solid/folder-plus";
import IconPencil from "~icons/fa6-solid/pencil";
import IconPlus from "~icons/fa6-solid/plus";

export default function ListShops() {
  const navigate = useNavigate();
  const environments = accountEnvironments.use();
  const shops = createMemo(async () => (await getAccountShops()).data ?? []);

  const envById = createMemo(() => new Map(environments().map((e) => [e.id, e])));
  const envCountByShop = createMemo(() => {
    const counts = new Map<number, number>();
    for (const e of environments()) if (e.shopId != null) counts.set(e.shopId, (counts.get(e.shopId) ?? 0) + 1);
    return counts;
  });
  const defaultEnv = (shop: AccountShop) =>
    shop.defaultEnvironmentId == null ? undefined : envById().get(shop.defaultEnvironmentId);
  const envCount = (shop: AccountShop) => envCountByShop().get(shop.id) ?? 0;

  return (
    <div class="space-y-6">
      <PageHeader title={t("shop.listTitle")}>
        <ButtonLink size="sm" href="/app/shops/new">
          <IconFolderPlus class="mr-1.5 size-3" />
          {t("shop.addShop")}
        </ButtonLink>
      </PageHeader>

      <Loading>
        <Show
          when={shops().length > 0}
          fallback={
            <EmptyState icon={IconFolder} title={t("shop.noShops")} description={t("shop.getStarted")}>
              <ButtonLink href="/app/shops/new">
                <IconPlus class="mr-1.5 size-3" />
                {t("shop.addShop")}
              </ButtonLink>
            </EmptyState>
          }
        >
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <For each={shops()} keyed={(s) => s.id}>
              {(shop) => (
                <a
                  href={shopHref(shop())}
                  class="group relative flex items-start gap-3 rounded-xl border bg-card p-4 shadow-sm transition-all duration-200 hover:border-primary/30 hover:shadow-md"
                >
                  <div class="flex size-10 shrink-0 items-center justify-center rounded-lg border bg-muted">
                    <Show
                      when={defaultEnv(shop())?.favicon}
                      fallback={<IconFolder class="size-4 text-muted-foreground/50" />}
                    >
                      {(favicon) => <img src={favicon()} alt="" class="size-5 rounded" />}
                    </Show>
                  </div>
                  <div class="min-w-0 flex-1">
                    <div class="flex items-center gap-2">
                      <span class="truncate font-semibold leading-tight transition-colors group-hover:text-primary">
                        {shop().name}
                      </span>
                      <Show when={defaultEnv(shop())}>{(env) => <StatusIcon status={env().status} />}</Show>
                    </div>
                    <Show when={shop().description}>
                      <p class="mt-0.5 truncate text-xs text-muted-foreground">{shop().description}</p>
                    </Show>
                    <div class="mt-1.5 flex items-center gap-2">
                      <Show when={defaultEnv(shop())}>
                        {(env) => (
                          <Badge variant="secondary" class="font-mono text-xs">
                            {env().shopwareVersion}
                          </Badge>
                        )}
                      </Show>
                      <Show when={envCount(shop()) > 1}>
                        <span class="text-xs text-muted-foreground">
                          {t("shop.envCount", { count: envCount(shop()) })}
                        </span>
                      </Show>
                    </div>
                  </div>

                  <Button
                    variant="ghost"
                    size="icon"
                    class="absolute top-2 right-2 size-7 opacity-0 transition-opacity group-hover:opacity-100"
                    title={t("nav.editShop")}
                    onClick={(e: MouseEvent) => {
                      e.preventDefault();
                      navigate(`/app/shops/${shop().id}/edit`);
                    }}
                  >
                    <IconPencil class="size-3" />
                  </Button>
                </a>
              )}
            </For>
          </div>
        </Show>
      </Loading>
    </div>
  );
}
