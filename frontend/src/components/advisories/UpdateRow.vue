<script setup lang="ts">
import type { Component } from "vue";

// One expandable line of the advisories page.
defineProps<{ icon: Component; tone: string; title: string; summary: string }>();
const open = defineModel<boolean>("open", { default: false });
</script>

<template>
  <div>
    <button
      type="button"
      class="flex w-full cursor-pointer items-start gap-3 p-4 text-left transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset sm:gap-4 sm:px-5"
      :aria-expanded="open"
      @click="open = !open"
    >
      <span class="flex size-9 shrink-0 items-center justify-center rounded-lg" :class="tone">
        <component :is="icon" class="size-4" />
      </span>
      <span class="min-w-0 flex-1">
        <span class="block font-medium break-words">{{ title }}</span>
        <span class="mt-0.5 block text-sm text-muted-foreground">{{ summary }}</span>
      </span>
      <slot name="badge" />
      <icon-fa6-solid:chevron-right
        class="mt-1.5 size-3 shrink-0 text-muted-foreground transition-transform"
        :class="{ 'rotate-90': open }"
      />
    </button>
    <div v-if="open" class="space-y-5 px-4 pt-1 pb-5 text-sm sm:pl-[4.75rem]">
      <slot />
    </div>
  </div>
</template>
