<template>
  <footer class="mt-auto border-t">
    <div
      class="mx-auto flex max-w-6xl items-center justify-between gap-4 px-6 py-5 max-sm:flex-col max-sm:text-center"
    >
      <div class="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Logo class="size-4" />
        <span>Shopmon</span>
        <span class="text-border">·</span>
        <span>{{ $t("footer.tagline") }}</span>
      </div>

      <nav class="flex items-center gap-4 text-xs">
        <button
          v-if="session"
          type="button"
          class="text-muted-foreground transition-colors hover:text-foreground"
          @click="open"
        >
          {{ $t("footer.whatsNew") }}
        </button>
        <RouterLink
          v-else
          :to="{ name: 'account.advisories.list' }"
          class="text-muted-foreground transition-colors hover:text-foreground"
        >
          {{ $t("nav.advisories") }}
        </RouterLink>
        <RouterLink
          :to="{ name: 'privacy' }"
          class="text-muted-foreground transition-colors hover:text-foreground"
        >
          {{ $t("footer.privacy") }}
        </RouterLink>
        <RouterLink
          :to="{ name: 'imprint' }"
          class="text-muted-foreground transition-colors hover:text-foreground"
        >
          {{ $t("footer.legalNotice") }}
        </RouterLink>
        <a
          href="https://github.com/FriendsOfShopware/shopmon/"
          target="_blank"
          rel="noopener"
          aria-label="GitHub"
          class="text-muted-foreground transition-colors hover:text-foreground"
        >
          <icon-mdi:github class="size-4" />
        </a>
      </nav>
    </div>

    <WhatsNewPanel v-if="session && wasOpened" />
  </footer>
</template>

<script setup lang="ts">
import { defineAsyncComponent, ref, watch } from "vue";
import Logo from "@/components/Logo.vue";
import { useSession } from "@/composables/useSession";
import { useWhatsNew } from "@/composables/useWhatsNew";

const WhatsNewPanel = defineAsyncComponent(() => import("./WhatsNewPanel.vue"));

const { session } = useSession();
const { isOpen, open } = useWhatsNew();

// Load the panel on first use, then keep it mounted for its closing animation.
const wasOpened = ref(isOpen.value);
watch(isOpen, (value) => {
  if (value) wasOpened.value = true;
});
</script>
