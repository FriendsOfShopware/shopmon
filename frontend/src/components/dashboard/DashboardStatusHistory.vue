<template>
  <CardSection
    :icon="IconChart"
    :title="$t('dashboard.statusHistory')"
    :description="$t('dashboard.statusHistoryDescription')"
  >
    <p v-if="peak === 0" class="flex items-center gap-2 text-sm text-muted-foreground">
      <StatusIcon status="green" class="shrink-0" />
      {{ $t("dashboard.statusHistoryEmpty") }}
    </p>
    <template v-else>
      <div class="flex gap-2">
        <div
          class="flex h-28 w-6 flex-col justify-between text-right text-xs leading-none tabular-nums text-muted-foreground"
          aria-hidden="true"
        >
          <span>{{ peak }}</span>
          <span>0</span>
        </div>
        <div class="flex h-28 min-w-0 flex-1 border-y">
          <TooltipProvider :delay-duration="0">
            <Tooltip v-for="day in days" :key="day.date">
              <TooltipTrigger as-child>
                <div
                  class="flex h-full min-w-0 flex-1 flex-col justify-end gap-0.5 px-px hover:bg-accent sm:px-0.5"
                >
                  <div
                    v-if="day.red > 0"
                    class="min-h-0.5 rounded-t-sm bg-destructive"
                    :style="{ height: `${(day.red / peak) * 100}%` }"
                  />
                  <div
                    v-if="day.yellow > 0"
                    class="min-h-0.5 bg-warning"
                    :class="{ 'rounded-t-sm': day.red === 0 }"
                    :style="{ height: `${(day.yellow / peak) * 100}%` }"
                  />
                </div>
              </TooltipTrigger>
              <TooltipContent>
                <div class="font-medium">{{ dayLabel(day.date) }}</div>
                <div>{{ $t("dashboard.errors") }}: {{ day.red }}</div>
                <div>{{ $t("dashboard.warnings") }}: {{ day.yellow }}</div>
                <div>{{ $t("dashboard.healthy") }}: {{ day.green }}</div>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
      </div>
      <div
        class="mt-2 flex items-center justify-between gap-3 pl-8 text-xs text-muted-foreground"
        aria-hidden="true"
      >
        <span>{{ dayLabel(days[0].date) }}</span>
        <span class="flex gap-4">
          <span class="flex items-center gap-1.5"
            ><i class="size-2.5 rounded-sm bg-warning" />{{ $t("dashboard.warnings") }}</span
          >
          <span class="flex items-center gap-1.5"
            ><i class="size-2.5 rounded-sm bg-destructive" />{{ $t("dashboard.errors") }}</span
          >
        </span>
        <span>{{ dayLabel(days[days.length - 1].date) }}</span>
      </div>
      <table class="sr-only">
        <caption>
          {{ $t("dashboard.statusHistoryDescription") }}
        </caption>
        <thead>
          <tr>
            <th scope="col">{{ $t("dashboard.day") }}</th>
            <th scope="col">{{ $t("dashboard.healthy") }}</th>
            <th scope="col">{{ $t("dashboard.warnings") }}</th>
            <th scope="col">{{ $t("dashboard.errors") }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="day in days" :key="day.date">
            <th scope="row">{{ dayLabel(day.date) }}</th>
            <td>{{ day.green }}</td>
            <td>{{ day.yellow }}</td>
            <td>{{ day.red }}</td>
          </tr>
        </tbody>
      </table>
    </template>
  </CardSection>
</template>

<script setup lang="ts">
import { computed } from "vue";
import type { DashboardStatusDay } from "@/api/generated";
import { formatDate } from "@/helpers/formatter";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import CardSection from "@/components/CardSection.vue";
import StatusIcon from "@/components/StatusIcon.vue";
import IconChart from "~icons/fa6-solid/chart-line";

const props = defineProps<{ days: DashboardStatusDay[] }>();

const peak = computed(() => Math.max(0, ...props.days.map((day) => day.yellow + day.red)));

// A bare date is parsed as UTC, which shows the day before in the Americas.
function dayLabel(date: string): string {
  return formatDate(`${date}T00:00:00`);
}
</script>
