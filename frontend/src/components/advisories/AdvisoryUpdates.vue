<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import type {
  AdvisoryProtection,
  AdvisoryUpdate,
  AdvisoryUpdates,
  AdvisoryUpdateShop,
} from "@/api/generated";
import EmptyState from "@/components/EmptyState.vue";
import SeverityBadge from "@/components/advisories/SeverityBadge.vue";
import UpdateAdvisories from "@/components/advisories/UpdateAdvisories.vue";
import UpdateRow from "@/components/advisories/UpdateRow.vue";
import UpdateShops from "@/components/advisories/UpdateShops.vue";
import IconArrowUp from "~icons/fa6-solid/arrow-up";
import IconShield from "~icons/fa6-solid/shield-halved";
import IconShieldCheck from "~icons/fa6-solid/shield-heart";

const props = defineProps<{ data: AdvisoryUpdates }>();

const { t } = useI18n();

const NAMES: Record<string, string> = {
  php: "PHP",
  mysql: "MySQL",
  mariadb: "MariaDB",
  "twig/twig": "Twig",
  "guzzlehttp/guzzle": "Guzzle",
  "phpseclib/phpseclib": "phpseclib",
  "dompdf/dompdf": "Dompdf",
};
// Their release lines are names people know, and differ from shop to shop.
const NAMED_LINES = ["php", "mysql", "mariadb"];
// Shops stay on theirs, so an unknown version has to name it.
const PINNED_LINES = ["Shopware", "Symfony"];

const groups = computed(() =>
  (["now", "next"] as const).flatMap((id) => {
    const rows = props.data.updates.filter((update) => update.urgent === (id === "now"));
    return rows.length > 0 ? [{ id, rows: rows.map(toRow) }] : [];
  }),
);

// What can't wait shows its shops right away.
const opened = ref(
  new Set(
    props.data.updates
      .filter((update) => update.urgent)
      .slice(0, 1)
      .map(key),
  ),
);

function setOpen(id: string, open: boolean) {
  if (open) opened.value.add(id);
  else opened.value.delete(id);
}

function key(update: AdvisoryUpdate): string {
  return `${update.subject} ${update.line}`;
}

function toRow(update: AdvisoryUpdate) {
  const count = update.advisories.length;
  // Without a known version, don't promise that an update closes them.
  const known = update.targetVersion !== null;
  let advisories = t(`advisories.updates.${known ? "closes" : "open"}`, { count }, count);
  if (update.packages.length > 1) {
    const packages = update.packages.length;
    advisories = t("advisories.updates.inPackages", { advisories, count: packages }, packages);
  }
  return {
    key: key(update),
    update,
    title: title(update),
    summary: `${advisories} · ${shopCount(update.shops)}`,
    plugin: plugin(update),
  };
}

function title(update: AdvisoryUpdate): string {
  let name = NAMES[update.subject] ?? update.subject;
  if (update.needsShopware) return t("advisories.updates.needsShopware", { name });
  const sameSubject = props.data.updates.filter((other) => other.subject === update.subject);
  const lineOnly = PINNED_LINES.includes(update.subject) && update.targetVersion === null;
  if (NAMED_LINES.includes(update.subject) || lineOnly || sameSubject.length > 1) {
    name += ` ${update.line}`;
  }
  return update.targetVersion === null
    ? t("advisories.updates.toUnknown", { name })
    : t("advisories.updates.to", { name, version: update.targetVersion });
}

function plugin({ plugin, advisories }: AdvisoryUpdate): string {
  if (!plugin) return "";
  const { version, advisoryCount: count } = plugin;
  const total = advisories.length;
  return count === total
    ? t("advisories.updates.pluginAll", { version, count }, count)
    : t("advisories.updates.plugin", { version, count, total });
}

function shopCount(shops: AdvisoryUpdateShop[]): string {
  const count = new Set(shops.map((shop) => shop.shopId)).size;
  return t("advisories.updates.shops", { count }, count);
}

function protectedTitle(protection: AdvisoryProtection): string {
  const count = protection.advisories.length;
  // Another environment of the same shop can still be open.
  const total = protection.shops.length;
  const environments = t("advisories.updates.environments", { count: total }, total);
  return t("advisories.updates.protectedAdvisories", { count, environments }, count);
}
</script>

<template>
  <div class="space-y-6">
    <EmptyState
      v-if="data.updates.length === 0"
      :icon="IconShieldCheck"
      :title="
        $t(data.shopsWithoutPackages > 0 ? 'advisories.emptyPartly' : 'advisories.emptyAffected')
      "
      :description="$t('advisories.emptyAffectedHint')"
    />

    <section v-for="group in groups" :key="group.id">
      <h2 class="font-semibold">{{ $t(`advisories.updates.${group.id}`) }}</h2>
      <p class="mb-3 text-sm text-muted-foreground">
        {{ $t(`advisories.updates.${group.id}Hint`) }}
      </p>
      <div class="divide-y overflow-hidden rounded-xl border bg-card">
        <UpdateRow
          v-for="row in group.rows"
          :key="row.key"
          :icon="IconArrowUp"
          :tone="
            row.update.urgent ? 'bg-destructive/10 text-destructive' : 'bg-warning/10 text-warning'
          "
          :title="row.title"
          :summary="row.summary"
          :open="opened.has(row.key)"
          @update:open="setOpen(row.key, $event)"
        >
          <template #badge>
            <SeverityBadge
              :severity="row.update.advisories[0]?.severity"
              class="mt-0.5 text-[10px]"
            />
          </template>
          <p v-if="row.plugin" class="flex items-start gap-2 rounded-lg bg-muted p-3">
            <icon-fa6-solid:shield-halved class="mt-0.5 size-4 shrink-0 text-primary" />
            {{ row.plugin }}
          </p>
          <div class="grid gap-5 md:grid-cols-2">
            <UpdateShops
              :title="$t('advisories.updates.affectedShops')"
              :shops="row.update.shops"
              class="min-w-0"
            />
            <div class="min-w-0 space-y-5">
              <UpdateAdvisories
                :title="
                  $t(
                    `advisories.updates.${row.update.targetVersion === null ? 'openAdvisories' : 'closedAdvisories'}`,
                  )
                "
                :advisories="row.update.advisories"
              />
              <div v-if="row.update.packages.length > 0">
                <h3 class="mb-2 text-xs text-muted-foreground">
                  {{ $t("advisories.updates.packages") }}
                </h3>
                <p class="font-mono text-xs break-words">{{ row.update.packages.join(", ") }}</p>
              </div>
            </div>
          </div>
        </UpdateRow>
      </div>
    </section>

    <section v-if="data.protected.length > 0">
      <h2 class="font-semibold">{{ $t("advisories.updates.protected") }}</h2>
      <p class="mb-3 text-sm text-muted-foreground">
        {{ $t("advisories.updates.protectedHint") }}
      </p>
      <div class="divide-y overflow-hidden rounded-xl border bg-card">
        <UpdateRow
          v-for="protection in data.protected"
          :key="protection.advisories[0]?.id"
          :icon="IconShield"
          tone="bg-success/10 text-success"
          :title="protectedTitle(protection)"
          :summary="$t('advisories.updates.protectedBy')"
        >
          <div class="grid gap-5 md:grid-cols-2">
            <UpdateShops
              :title="$t('advisories.updates.protectedEnvironments')"
              count-environments
              :shops="protection.shops"
              class="min-w-0"
            />
            <UpdateAdvisories
              :title="$t('advisories.updates.protectedList')"
              :advisories="protection.advisories"
              class="min-w-0"
            />
          </div>
        </UpdateRow>
      </div>
    </section>

    <p v-if="data.shopsWithoutPackages > 0" class="text-sm text-muted-foreground">
      {{
        $t(
          "advisories.updates.withoutPackages",
          { count: data.shopsWithoutPackages },
          data.shopsWithoutPackages,
        )
      }}
    </p>
  </div>
</template>
