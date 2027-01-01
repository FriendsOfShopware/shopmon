<template>
  <div class="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_18rem]">
    <Card class="min-w-0">
      <CardContent class="space-y-5">
        <div>
          <h2 class="text-lg font-semibold">{{ title }}</h2>
          <p class="mt-1 text-sm leading-relaxed text-muted-foreground">{{ intro }}</p>
        </div>
        <slot />
      </CardContent>
    </Card>
    <aside class="space-y-3 text-sm leading-relaxed text-muted-foreground lg:pt-2">
      <h3 class="font-semibold text-foreground">{{ asideTitle }}</h3>
      <slot name="aside" />
    </aside>
  </div>
</template>

<script setup lang="ts">
import { Card, CardContent } from "@/components/ui/card";

defineProps<{ title: string; intro: string; asideTitle: string }>();
</script>
