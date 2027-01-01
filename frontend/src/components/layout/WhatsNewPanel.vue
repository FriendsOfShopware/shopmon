<template>
  <Sheet :open="isOpen" @update:open="(value: boolean) => !value && close()">
    <SheetContent class="w-full gap-0 sm:max-w-md">
      <SheetHeader class="border-b px-5 py-4 pr-12">
        <SheetTitle>{{ $t("whatsNew.title") }}</SheetTitle>
        <SheetDescription>{{ $t("whatsNew.description") }}</SheetDescription>
      </SheetHeader>

      <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5">
        <section v-for="month in months" :key="month.label" class="mb-8">
          <h3 class="mb-3 text-xs font-medium text-muted-foreground">{{ month.label }}</h3>
          <ul class="space-y-5">
            <li v-for="entry in month.entries" :key="entry.id">
              <div class="flex items-start justify-between gap-3">
                <h4 class="text-sm font-semibold">{{ entry.content[language].title }}</h4>
                <Badge v-if="newIds.includes(entry.id)" class="shrink-0">
                  {{ $t("whatsNew.new") }}
                </Badge>
              </div>
              <p class="mt-1 text-sm leading-relaxed text-muted-foreground">
                {{ entry.content[language].text }}
              </p>
              <RouterLink
                v-if="entry.to"
                :to="entry.to"
                class="mt-1.5 inline-block text-sm font-medium text-primary hover:underline"
                @click="close"
              >
                {{ $t("whatsNew.goTo", { page: pageTitle(entry.to) }) }}
              </RouterLink>
            </li>
          </ul>
        </section>

        <SponsorShowcase
          :sponsors="sponsors"
          :title="$t('whatsNew.sponsors')"
          title-tag="h3"
          compact
          class="border-t pt-5"
        />
      </div>
    </SheetContent>
  </Sheet>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { useRouter, type RouteLocationRaw } from "vue-router";
import SponsorShowcase from "@/components/SponsorShowcase.vue";
import { Badge } from "@/components/ui/badge";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useWhatsNew } from "@/composables/useWhatsNew";
import { sponsors } from "@/data/sponsors";
import { whatsNewEntries, type WhatsNewEntry } from "@/data/whatsNew";
import type { AppLocale } from "@/i18n";

const { t, locale } = useI18n();
const router = useRouter();
const { isOpen, newIds, close } = useWhatsNew();

const language = computed<AppLocale>(() => (String(locale.value) === "de" ? "de" : "en"));

const months = computed(() => {
  // Dates have no time, so format them in UTC to keep the month everywhere.
  const format = new Intl.DateTimeFormat(language.value, {
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  });
  const groups: { label: string; entries: WhatsNewEntry[] }[] = [];
  for (const entry of whatsNewEntries) {
    const label = format.format(new Date(entry.date));
    const current = groups.at(-1);
    if (current?.label === label) current.entries.push(entry);
    else groups.push({ label, entries: [entry] });
  }
  return groups;
});

function pageTitle(to: RouteLocationRaw): string {
  return t(router.resolve(to).meta.titleKey ?? "");
}
</script>
