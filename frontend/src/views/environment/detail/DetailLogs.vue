<template>
  <div class="space-y-4">
    <div v-if="loadingFiles" class="py-16 text-center text-sm text-muted-foreground">
      {{ $t("common.loading") }}
    </div>

    <EmptyState
      v-else-if="forbidden"
      :icon="IconLock"
      :title="$t('logs.forbidden')"
      :description="$t('logs.forbiddenHint')"
      size="sm"
    />

    <div
      v-else-if="filesError"
      class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-destructive/20 bg-destructive/5 px-4 py-3"
    >
      <div class="min-w-0 text-sm">
        <div class="font-medium">{{ $t("logs.loadFailed") }}</div>
        <p class="mt-1 break-words text-muted-foreground">{{ filesError }}</p>
      </div>
      <Button variant="outline" size="sm" @click="loadFiles">{{ $t("common.retry") }}</Button>
    </div>

    <EmptyState
      v-else-if="status === 'unsupported'"
      :icon="IconPlug"
      :title="$t('logs.unsupported')"
      :description="$t('logs.unsupportedHint')"
      size="sm"
    >
      <div class="flex flex-wrap justify-center gap-2">
        <Button as-child variant="outline" size="sm">
          <a
            href="https://github.com/FriendsOfShopware/FroshTools"
            target="_blank"
            rel="noopener noreferrer"
          >
            {{ $t("logs.getFroshTools") }}
          </a>
        </Button>
        <Button variant="outline" size="sm" @click="loadFiles">{{ $t("logs.checkAgain") }}</Button>
      </div>
    </EmptyState>

    <EmptyState
      v-else-if="status === 'missing_privilege'"
      :icon="IconKey"
      :title="$t('logs.missingPrivilege')"
      :description="$t('logs.missingPrivilegeHint')"
      size="sm"
    >
      <div class="flex flex-wrap justify-center gap-2">
        <code
          v-for="privilege in missingPrivileges"
          :key="privilege"
          class="rounded bg-muted px-2 py-1 text-xs"
          >{{ privilege }}</code
        >
      </div>
      <Button variant="outline" size="sm" @click="loadFiles">{{ $t("logs.checkAgain") }}</Button>
    </EmptyState>

    <EmptyState v-else-if="!files.length" :icon="IconFile" :title="$t('logs.noFiles')" size="sm" />

    <template v-else>
      <div class="flex flex-wrap items-center gap-2">
        <div class="min-w-0 flex-1 sm:max-w-sm">
          <FilterSelect
            id="log-file"
            :model-value="file"
            :label="$t('logs.file')"
            :options="fileOptions"
            searchable
            @update:model-value="selectFile"
          />
        </div>
        <Button
          variant="outline"
          size="icon"
          class="size-9 shrink-0"
          :aria-label="$t('common.refresh')"
          :title="$t('common.refresh')"
          :disabled="loadingEntries"
          @click="loadEntries()"
        >
          <icon-fa6-solid:rotate :class="['size-3.5', { 'animate-spin': loadingEntries }]" />
        </Button>
        <div class="flex w-full gap-2 sm:ml-auto sm:w-auto">
          <div class="w-40 shrink-0">
            <FilterSelect
              id="log-level"
              v-model="levelFilter"
              :label="$t('logs.level')"
              :options="levelOptions"
            />
          </div>
          <div class="relative min-w-0 flex-1 sm:w-56 sm:flex-none">
            <icon-fa6-solid:magnifying-glass
              class="pointer-events-none absolute left-2.5 top-1/2 size-3 -translate-y-1/2 text-muted-foreground"
            />
            <Input
              v-model="search"
              type="search"
              :placeholder="$t('logs.search')"
              class="h-9 pl-8 text-sm"
            />
          </div>
        </div>
      </div>

      <div
        v-if="entriesError"
        class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-destructive/20 bg-destructive/5 px-4 py-3 text-sm"
      >
        <span class="min-w-0 break-words">{{ entriesError }}</span>
        <Button variant="outline" size="sm" @click="entries.length ? loadOlder() : loadFiles()">
          {{ $t("common.retry") }}
        </Button>
      </div>

      <div
        v-if="loadingEntries && !entries.length"
        class="py-16 text-center text-sm text-muted-foreground"
      >
        {{ $t("common.loading") }}
      </div>

      <ul v-else-if="visibleRecords.length" class="divide-y overflow-hidden rounded-xl border">
        <li v-for="record in visibleRecords" :key="record.key">
          <button
            type="button"
            class="flex w-full cursor-pointer items-start gap-3 px-4 py-2.5 text-left transition-colors hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:outline-none"
            :aria-expanded="expanded.has(record.key)"
            @click="toggle(record.key)"
          >
            <icon-fa6-solid:chevron-right
              :class="[
                'mt-1 size-2.5 shrink-0 text-muted-foreground transition-transform',
                { 'rotate-90': expanded.has(record.key) },
              ]"
            />
            <span class="flex min-w-0 flex-1 flex-col gap-1 lg:flex-row lg:gap-3">
              <span
                v-if="record.entry.level"
                class="flex shrink-0 items-center gap-3 text-xs lg:h-5"
              >
                <span
                  :class="[
                    'w-20 shrink-0 rounded px-1.5 py-0.5 text-center font-medium',
                    levelClass(record.entry.level),
                  ]"
                  >{{ record.entry.level }}</span
                >
                <time
                  :datetime="record.entry.date"
                  class="shrink-0 tabular-nums text-muted-foreground"
                  >{{ entryTime(record.entry.date) }}</time
                >
                <span
                  class="truncate text-muted-foreground lg:w-28"
                  :title="record.entry.channel"
                  >{{ record.entry.channel }}</span
                >
              </span>
              <span
                class="line-clamp-2 min-w-0 flex-1 break-words font-mono text-xs leading-5 lg:line-clamp-1 lg:break-all"
                >{{ record.entry.message }}</span
              >
            </span>
          </button>

          <div v-if="expanded.has(record.key)" class="space-y-3 border-t bg-muted/30 px-4 py-3">
            <div v-for="part in details(record)" :key="part.label">
              <div class="mb-1 text-xs font-medium text-muted-foreground">{{ part.label }}</div>
              <pre
                class="max-h-96 overflow-auto rounded-lg border bg-background p-3 font-mono text-xs leading-5 whitespace-pre-wrap [overflow-wrap:anywhere]"
                >{{ part.text }}</pre>
            </div>
            <div class="flex flex-wrap items-center justify-between gap-2">
              <Button variant="outline" size="sm" @click="copy(record)">
                <icon-fa6-solid:copy class="mr-1.5 size-3" />
                {{ $t("logs.copy") }}
              </Button>
              <span v-if="record.entry.truncated" class="text-xs text-muted-foreground">
                {{ $t("logs.truncated") }}
              </span>
            </div>
          </div>
        </li>
      </ul>

      <EmptyState
        v-else-if="!entriesError"
        :icon="IconFile"
        :title="entries.length ? $t('logs.noMatch') : $t('logs.emptyFile')"
        :description="entries.length && hasMore ? $t('logs.noMatchHint') : undefined"
        size="sm"
      />

      <div
        v-if="entries.length"
        class="flex flex-wrap items-center justify-between gap-3 text-xs text-muted-foreground"
      >
        <span>
          {{ $t("logs.loadedLines", { count: entries.length }, entries.length) }}
          {{ $t("logs.notStored") }}
        </span>
        <Button
          v-if="hasMore"
          variant="outline"
          size="sm"
          :disabled="loadingEntries"
          @click="loadOlder"
        >
          {{ $t("logs.loadOlder") }}
        </Button>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute } from "vue-router";
import { useI18n } from "vue-i18n";

import {
  getEnvironmentLogEntries,
  getEnvironmentLogFiles,
  type EnvironmentLogEntry,
  type EnvironmentLogFiles,
} from "@/api/generated";
import { apiErrorMessage } from "@/helpers/apiError";
import { formatDateTime } from "@/helpers/formatter";
import {
  appendLogPage,
  groupLogEntries,
  LOG_LEVELS,
  levelGroup,
  matchesLevel,
  matchesSearch,
  prettyJson,
  recordText,
  type LogLevelFilter,
  type LogRecord,
} from "@/helpers/shopLogs";
import { useAlert } from "@/composables/useAlert";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import EmptyState from "@/components/EmptyState.vue";
import FilterSelect from "@/components/FilterSelect.vue";
import IconFile from "~icons/fa6-solid/file-lines";
import IconKey from "~icons/fa6-solid/key";
import IconLock from "~icons/fa6-solid/lock";
import IconPlug from "~icons/fa6-solid/plug";

const PAGE_SIZE = 100;

const route = useRoute();
const { t } = useI18n();
const { success, error } = useAlert();

const loadingFiles = ref(true);
const filesError = ref("");
const forbidden = ref(false);
const status = ref<EnvironmentLogFiles["status"]>("available");
const missingPrivileges = ref<string[]>([]);
const files = ref<string[]>([]);
const file = ref("");

const loadingEntries = ref(false);
const entriesError = ref("");
const entries = ref<EnvironmentLogEntry[]>([]);
const nextOffset = ref(0);
const hasMore = ref(false);
const expanded = ref(new Set<number>());

const levelFilter = ref<LogLevelFilter>("all");
const search = ref("");

const levelOptions = computed<{ value: LogLevelFilter; label: string }[]>(() => [
  { value: "all", label: t("logs.allLevels") },
  { value: "errors", label: t("logs.errorAndAbove") },
  ...LOG_LEVELS.map((level) => ({ value: level, label: level })),
]);

const fileOptions = computed(() => files.value.map((name) => ({ value: name, label: name })));
const records = computed(() => groupLogEntries(entries.value));
const visibleRecords = computed(() =>
  records.value.filter(
    (record) =>
      matchesLevel(record.entry.level, levelFilter.value) && matchesSearch(record, search.value),
  ),
);

function environmentId(): number {
  return Number(route.params.environmentId);
}

// Every load that replaces what is on screen takes a new number. A response
// for an older one (another environment, file or refresh) is dropped.
let sequence = 0;

async function loadFiles() {
  const current = ++sequence;
  loadingFiles.value = true;
  loadingEntries.value = false;
  filesError.value = "";
  forbidden.value = false;
  resetEntries();

  const result = await getEnvironmentLogFiles({ path: { environmentId: environmentId() } }).catch(
    (err: unknown) => ({ data: undefined, error: err, response: undefined }),
  );
  if (current !== sequence) return;

  loadingFiles.value = false;
  if (!result.data) {
    forbidden.value = result.response?.status === 403;
    filesError.value = apiErrorMessage(result.error, t("logs.loadFailed"));
    return;
  }

  status.value = result.data.status;
  missingPrivileges.value = result.data.missingPrivileges;
  files.value = result.data.files;
  if (!files.value.includes(file.value)) file.value = files.value[0] ?? "";
  if (file.value) await loadEntries();
}

function resetEntries() {
  entries.value = [];
  nextOffset.value = 0;
  hasMore.value = false;
  entriesError.value = "";
  expanded.value = new Set();
}

function selectFile(name: string) {
  if (name === file.value) return;
  file.value = name;
  resetEntries();
  void loadEntries();
}

// Without an offset this replaces the list with the newest lines.
async function loadEntries(offset = 0) {
  const current = ++sequence;
  loadingEntries.value = true;
  entriesError.value = "";

  const result = await getEnvironmentLogEntries({
    path: { environmentId: environmentId() },
    query: { file: file.value, offset, limit: PAGE_SIZE },
  }).catch((err: unknown) => ({ data: undefined, error: err }));
  if (current !== sequence) return;

  loadingEntries.value = false;
  if (!result.data) {
    entriesError.value = apiErrorMessage(result.error, t("logs.loadFailed"));
    return;
  }

  if (offset === 0) resetEntries();
  entries.value = appendLogPage(entries.value, result.data.entries);
  nextOffset.value = result.data.nextOffset;
  hasMore.value = result.data.hasMore;
}

function loadOlder() {
  void loadEntries(nextOffset.value);
}

function toggle(key: number) {
  if (!expanded.value.delete(key)) expanded.value.add(key);
}

function levelClass(level: string): string {
  switch (levelGroup(level)) {
    case "error":
      return "bg-destructive/10 text-destructive";
    case "warning":
      return "bg-warning/10 text-warning";
    default:
      return "bg-muted text-muted-foreground";
  }
}

function entryTime(date?: string): string {
  if (!date) return "";
  return Number.isNaN(Date.parse(date)) ? date : formatDateTime(date);
}

function details(record: LogRecord): { label: string; text: string }[] {
  const { message, context, extra } = record.entry;
  return [
    { label: t("logs.message"), text: message },
    { label: t("logs.context"), text: context ? prettyJson(context) : "" },
    { label: t("logs.extra"), text: extra ? prettyJson(extra) : "" },
    { label: t("logs.moreLines"), text: record.continuation.join("\n") },
  ].filter((part) => part.text);
}

async function copy(record: LogRecord) {
  try {
    await navigator.clipboard.writeText(recordText(record));
    success(t("logs.copied"));
  } catch {
    error(t("shop.clipboardUnavailable"));
  }
}

watch(
  () => route.params.environmentId,
  () => {
    file.value = "";
    files.value = [];
    void loadFiles();
  },
  { immediate: true },
);
</script>
