<template>
  <form
    class="space-y-5 rounded-xl border bg-card p-4 shadow-sm"
    :aria-label="$t('dashboard.customize')"
    @submit.prevent="emit('save')"
  >
    <template v-if="draft.id !== DEFAULT_DASHBOARD_ID">
      <label class="block space-y-1.5 text-sm">
        <span class="font-medium">{{ $t("dashboard.name") }}</span>
        <Input
          v-model="draft.name"
          required
          maxlength="60"
          :placeholder="$t('dashboard.namePlaceholder')"
        />
      </label>

      <fieldset class="space-y-2 text-sm">
        <legend class="mb-1.5 font-medium">{{ $t("dashboard.shops") }}</legend>
        <label class="flex items-center gap-2">
          <input v-model="draft.allShops" type="radio" name="dashboard-shops" :value="true" />
          {{ $t("dashboard.allShops") }}
        </label>
        <label class="flex items-center gap-2">
          <input v-model="draft.allShops" type="radio" name="dashboard-shops" :value="false" />
          {{ $t("dashboard.chosenShops", { count: draft.shopIds.length }) }}
        </label>
        <template v-if="!draft.allShops">
          <Input
            v-if="shops.length > 8"
            v-model="search"
            type="search"
            :placeholder="$t('dashboard.searchShops')"
            :aria-label="$t('dashboard.searchShops')"
            @keydown.enter.prevent
          />
          <ul class="max-h-56 overflow-y-auto rounded-md border p-1">
            <li v-for="shop in matchingShops" :key="shop.id">
              <label class="flex items-center gap-2 rounded px-2 py-1.5 hover:bg-accent">
                <input v-model="draft.shopIds" type="checkbox" :value="shop.id" />
                <span class="min-w-0 truncate">{{ shop.name }}</span>
              </label>
            </li>
            <li v-if="matchingShops.length === 0" class="px-2 py-1.5 text-muted-foreground">
              {{ $t("dashboard.noShopMatches") }}
            </li>
          </ul>
        </template>
        <p v-if="shopsChanged" class="text-xs text-muted-foreground">
          {{ $t("dashboard.shopsAfterSave") }}
        </p>
      </fieldset>
    </template>

    <div class="space-y-2 text-sm">
      <h2 class="font-medium">{{ $t("dashboard.widgets") }}</h2>
      <ul class="space-y-1">
        <li
          v-for="(widget, index) in draft.widgets"
          :key="widget.type"
          class="rounded-md bg-muted p-2"
          :class="{ 'opacity-50': dragged === index }"
          draggable="true"
          @dragstart="startDrag($event, index)"
          @dragover.prevent="dragOver(index)"
          @drop.prevent
          @dragend="dragged = null"
        >
          <div class="flex items-center gap-1">
            <icon-fa6-solid:grip-vertical
              class="mr-1 size-3 shrink-0 cursor-grab text-muted-foreground"
            />
            <span class="min-w-0 flex-1 truncate">{{ $t(WIDGET_TITLES[widget.type]) }}</span>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              class="size-7"
              :disabled="index === 0"
              :aria-label="$t('dashboard.moveUp', { widget: $t(WIDGET_TITLES[widget.type]) })"
              @click="move(index, index - 1)"
            >
              <icon-fa6-solid:chevron-up class="size-3" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              class="size-7"
              :disabled="index === draft.widgets.length - 1"
              :aria-label="$t('dashboard.moveDown', { widget: $t(WIDGET_TITLES[widget.type]) })"
              @click="move(index, index + 1)"
            >
              <icon-fa6-solid:chevron-down class="size-3" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              class="size-7"
              :disabled="draft.widgets.length === 1"
              :aria-label="$t('dashboard.removeWidget', { widget: $t(WIDGET_TITLES[widget.type]) })"
              @click="draft.widgets.splice(index, 1)"
            >
              <icon-fa6-solid:xmark class="size-3" />
            </Button>
          </div>
          <div
            class="mt-1.5 hidden gap-1 pl-5 lg:flex"
            role="group"
            :aria-label="$t('dashboard.widthOf', { widget: $t(WIDGET_TITLES[widget.type]) })"
          >
            <button
              v-for="width in WIDGET_WIDTHS"
              :key="width"
              type="button"
              class="rounded border px-2 py-0.5 text-xs transition-colors"
              :class="
                widget.width === width
                  ? 'border-primary bg-background text-primary'
                  : 'border-transparent text-muted-foreground hover:bg-background'
              "
              :aria-pressed="widget.width === width"
              @click="widget.width = width"
            >
              {{ $t(`dashboard.width.${width}`) }}
            </button>
          </div>
        </li>
      </ul>
      <ul v-if="unusedWidgets.length > 0" class="space-y-1">
        <li
          v-for="type in unusedWidgets"
          :key="type"
          class="flex items-center gap-2 py-0.5 pl-7 pr-2 text-muted-foreground"
        >
          <span class="min-w-0 flex-1 truncate">{{ $t(WIDGET_TITLES[type]) }}</span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            class="h-7 text-primary"
            :aria-label="$t('dashboard.addWidgetNamed', { widget: $t(WIDGET_TITLES[type]) })"
            @click="draft.widgets.push(newWidget(type))"
            >{{ $t("dashboard.addWidget") }}</Button
          >
        </li>
      </ul>
    </div>

    <Alert v-if="error" variant="destructive">
      <AlertDescription>{{ error }}</AlertDescription>
    </Alert>

    <div
      class="sticky bottom-0 xl:-bottom-4 -mx-4 -mb-4 flex flex-wrap items-center gap-2 rounded-b-xl border-t bg-card px-4 py-3"
    >
      <Button
        type="submit"
        :disabled="saving || !draft.widgets.length || (!draft.allShops && !draft.shopIds.length)"
        >{{ $t("dashboard.save") }}</Button
      >
      <Button type="button" variant="outline" :disabled="saving" @click="emit('cancel')">{{
        $t("common.cancel")
      }}</Button>
      <Button
        v-if="draft.id"
        type="button"
        variant="ghost"
        class="ml-auto"
        :class="{ 'text-destructive': draft.id !== DEFAULT_DASHBOARD_ID }"
        :disabled="saving"
        @click="emit('remove')"
        >{{
          draft.id === DEFAULT_DASHBOARD_ID
            ? $t("dashboard.resetLayout")
            : $t("dashboard.deleteDashboard")
        }}</Button
      >
    </div>
  </form>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import type { AccountShop, Dashboard } from "@/api/generated";
import {
  DEFAULT_DASHBOARD_ID,
  WIDGET_TITLES,
  WIDGET_TYPES,
  WIDGET_WIDTHS,
  newWidget,
} from "@/helpers/dashboard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

const props = defineProps<{
  shops: AccountShop[];
  /** The preview still shows the shops as last saved. */
  shopsChanged: boolean;
  saving: boolean;
  error: string;
}>();
const draft = defineModel<Dashboard>("draft", { required: true });
const emit = defineEmits<{ save: []; cancel: []; remove: [] }>();

const search = ref("");
// Shops chosen earlier come first, or they would be lost in a long list. The
// order stays as it was on opening, so rows don't jump while being ticked.
const initiallyChosen = new Set(draft.value.shopIds);
const orderedShops = computed(() => [
  ...props.shops.filter((shop) => initiallyChosen.has(shop.id)),
  ...props.shops.filter((shop) => !initiallyChosen.has(shop.id)),
]);
const matchingShops = computed(() => {
  const term = search.value.trim().toLowerCase();
  return orderedShops.value.filter((shop) => shop.name.toLowerCase().includes(term));
});
const unusedWidgets = computed(() =>
  WIDGET_TYPES.filter((type) => !draft.value.widgets.some((widget) => widget.type === type)),
);

function move(from: number, to: number) {
  const [widget] = draft.value.widgets.splice(from, 1);
  draft.value.widgets.splice(to, 0, widget);
}

// Pointer dragging; the arrow buttons do the same for keyboard and touch.
const dragged = ref<number | null>(null);

function startDrag(event: DragEvent, index: number) {
  dragged.value = index;
  // Firefox only starts a drag that carries data.
  event.dataTransfer?.setData("text/plain", "");
}

function dragOver(index: number) {
  if (dragged.value === null || dragged.value === index) return;
  move(dragged.value, index);
  dragged.value = index;
}
</script>
