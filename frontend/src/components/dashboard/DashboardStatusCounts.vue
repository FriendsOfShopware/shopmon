<template>
  <div class="@container">
    <div
      class="grid grid-cols-2 divide-x overflow-hidden rounded-xl border bg-card shadow-sm @lg:grid-cols-4"
    >
      <button
        type="button"
        class="px-4 py-3 text-left transition-colors hover:bg-accent disabled:pointer-events-none sm:px-5"
        :class="{ 'bg-accent': filterable && filter === null }"
        :aria-pressed="filter === null"
        :disabled="!filterable"
        @click="emit('select', null)"
      >
        <div class="text-2xl font-bold tabular-nums">
          {{ shops }}
        </div>
        <div class="text-xs text-muted-foreground">{{ $t("dashboard.shops") }}</div>
      </button>
      <button
        type="button"
        class="px-4 py-3 text-left transition-colors hover:bg-accent disabled:pointer-events-none sm:px-5"
        :class="{ 'bg-accent': filterable && filter === 'green' }"
        :aria-pressed="filter === 'green'"
        :disabled="!filterable || green === 0"
        @click="emit('select', 'green')"
      >
        <div class="text-2xl font-bold tabular-nums text-success">
          {{ green }}
        </div>
        <div class="text-xs text-muted-foreground">{{ $t("dashboard.healthy") }}</div>
      </button>
      <button
        type="button"
        class="px-4 py-3 text-left transition-colors hover:bg-accent disabled:pointer-events-none sm:px-5"
        :class="{ 'bg-accent': filterable && filter === 'yellow' }"
        :aria-pressed="filter === 'yellow'"
        :disabled="!filterable || yellow === 0"
        @click="emit('select', 'yellow')"
      >
        <div
          class="text-2xl font-bold tabular-nums"
          :class="yellow > 0 ? 'text-warning' : 'text-muted-foreground'"
        >
          {{ yellow }}
        </div>
        <div class="text-xs text-muted-foreground">{{ $t("dashboard.warnings") }}</div>
      </button>
      <button
        type="button"
        class="px-4 py-3 text-left transition-colors hover:bg-accent disabled:pointer-events-none sm:px-5"
        :class="{ 'bg-accent': filterable && filter === 'red' }"
        :aria-pressed="filter === 'red'"
        :disabled="!filterable || red === 0"
        @click="emit('select', 'red')"
      >
        <div
          class="text-2xl font-bold tabular-nums"
          :class="red > 0 ? 'text-destructive' : 'text-muted-foreground'"
        >
          {{ red }}
        </div>
        <div class="text-xs text-muted-foreground">{{ $t("dashboard.errors") }}</div>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { StatusFilter } from "@/helpers/dashboard";

defineProps<{
  shops: number;
  green: number;
  yellow: number;
  red: number;
  filter: StatusFilter | null;
  /** Whether the dashboard has a shop list that a click can filter. */
  filterable: boolean;
}>();
const emit = defineEmits<{ select: [StatusFilter | null] }>();
</script>
