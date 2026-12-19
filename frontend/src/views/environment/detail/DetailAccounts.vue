<template>
  <div class="space-y-6">
    <div v-if="loading" class="py-16 text-center text-sm text-muted-foreground">
      {{ $t("common.loading") }}
    </div>

    <div
      v-else-if="loadFailed"
      class="rounded-xl border border-destructive/20 bg-destructive/5 px-4 py-3"
    >
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="text-sm font-medium">{{ $t("accounts.loadFailed") }}</div>
        <Button variant="outline" size="sm" @click="load">{{ $t("common.retry") }}</Button>
      </div>
    </div>

    <template v-else-if="data">
      <!-- Summary bar, mirroring the checks tab -->
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard
          :icon="IconCircleXmark"
          :value="counts.red"
          :label="$t('accounts.criticalFindings')"
          color="destructive"
        />
        <StatCard
          :icon="IconCircleInfo"
          :value="counts.yellow"
          :label="$t('accounts.warningFindings')"
          color="warning"
        />
        <StatCard
          :icon="IconLightbulb"
          :value="data.postureHints.length"
          :label="$t('accounts.postureTitle')"
          color="muted"
        />
        <StatCard
          :icon="IconUserShield"
          :value="data.accountCount"
          :label="$t('accounts.monitored')"
          color="primary"
        />
      </div>

      <!-- State banners -->
      <div
        v-if="!data.enabled"
        class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-dashed px-4 py-3"
      >
        <div class="text-sm">
          <span class="font-medium">{{ $t("accounts.disabled") }}</span>
          <span class="text-muted-foreground"> — {{ $t("accounts.disabledHint") }}</span>
        </div>
        <Button as-child variant="outline" size="sm">
          <RouterLink :to="settingsRoute">{{ $t("accounts.toSettings") }}</RouterLink>
        </Button>
      </div>
      <div
        v-else-if="!data.supported"
        class="rounded-xl border border-warning/20 bg-warning/5 px-4 py-3 text-sm"
      >
        <span class="font-medium">{{ $t("accounts.notSupported") }}</span>
        <span class="text-muted-foreground"> — {{ $t("accounts.notSupportedHint") }}</span>
      </div>
      <div v-else-if="!data.baselineAt" class="rounded-xl border border-dashed px-4 py-3 text-sm">
        <span class="font-medium">{{ $t("accounts.baselinePending") }}</span>
        <span class="text-muted-foreground"> — {{ $t("accounts.baselinePendingHint") }}</span>
      </div>
      <div
        v-if="data.lastError"
        class="rounded-xl border border-destructive/20 bg-destructive/5 px-4 py-3"
      >
        <div class="text-sm font-medium">{{ $t("accounts.error") }}</div>
        <p class="mt-1 break-words text-sm text-muted-foreground">{{ data.lastError }}</p>
      </div>

      <!-- Findings awaiting review -->
      <section class="space-y-2">
        <h2 class="text-base font-semibold">
          {{ $t("accounts.openFindings") }}
          <span v-if="data.openFindings.length" class="text-muted-foreground">
            ({{ data.openFindings.length }})
          </span>
        </h2>

        <div
          v-if="selectable"
          class="flex min-h-8 flex-wrap items-center justify-between gap-3 px-4"
        >
          <label class="flex cursor-pointer items-center gap-3 text-sm">
            <input
              type="checkbox"
              class="size-4 rounded border-gray-300 text-primary focus:ring-primary"
              :checked="allSelected"
              :indeterminate="selectedFindings.length > 0 && !allSelected"
              @change="toggleAll"
            />
            {{ $t("accounts.selectAll") }}
            <span
              v-if="data.openFindings.length > MAX_ACKNOWLEDGE_BATCH"
              class="text-muted-foreground"
            >
              {{ $t("accounts.selectLimit", { count: MAX_ACKNOWLEDGE_BATCH }) }}
            </span>
          </label>
          <Button
            v-if="selectedFindings.length"
            size="sm"
            @click="openAcknowledge(selectedFindings)"
          >
            {{ $t("accounts.acknowledgeSelected", { count: selectedFindings.length }) }}
          </Button>
        </div>

        <EmptyState
          v-if="!data.openFindings.length"
          :icon="IconShieldCheck"
          :title="$t('accounts.noFindings')"
          size="sm"
        />

        <div
          v-for="finding in data.openFindings"
          v-else
          :key="finding.id"
          :class="[
            'rounded-xl border px-4 py-3',
            finding.level === 'red'
              ? 'border-destructive/20 bg-destructive/5'
              : 'border-warning/20 bg-warning/5',
          ]"
        >
          <div class="flex items-start gap-3">
            <input
              v-if="selectable"
              type="checkbox"
              class="mt-0.5 size-4 shrink-0 cursor-pointer rounded border-gray-300 text-primary focus:ring-primary"
              :aria-label="
                $t('accounts.selectFinding', { change: translateAccountChange(finding) })
              "
              :checked="selected.has(selectionKey(finding))"
              :disabled="selectionFull && !selected.has(selectionKey(finding))"
              @change="toggleFinding(finding)"
            />
            <StatusIcon :status="finding.level" class="mt-0.5 shrink-0" />
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium">{{ translateAccountChange(finding) }}</div>
              <AccountFacts :entry="finding" class="mt-2" />
            </div>
            <div class="flex shrink-0 items-center gap-1">
              <Button
                v-if="finding.adminUrl"
                as-child
                variant="ghost"
                size="icon"
                class="size-7"
                :title="$t('accounts.openInShopware')"
              >
                <a :href="finding.adminUrl" target="_blank" rel="noopener noreferrer">
                  <icon-fa6-solid:arrow-up-right-from-square class="size-3" />
                </a>
              </Button>
              <Button variant="outline" size="sm" @click="openAcknowledge([finding])">
                {{ $t("accounts.acknowledge") }}
              </Button>
            </div>
          </div>
        </div>
      </section>

      <!-- Hints: observations about existing accounts, never an alert -->
      <section v-if="data.postureHints.length" class="space-y-2">
        <h2 class="text-base font-semibold">{{ $t("accounts.postureTitle") }}</h2>
        <div class="space-y-2">
          <div
            v-for="(hint, index) in data.postureHints"
            :key="`${hint.hint}-${hint.label}-${index}`"
            class="flex items-start gap-3 rounded-xl border px-4 py-3"
          >
            <icon-fa6-solid:lightbulb class="mt-1 size-3.5 shrink-0 text-muted-foreground" />
            <div class="min-w-0 flex-1">
              <div class="text-sm">{{ translateAccountHint(hint) }}</div>
              <dl class="mt-1.5 flex flex-wrap gap-x-5 gap-y-1 text-xs text-muted-foreground">
                <Fact
                  :label="$t('accounts.facts.kind')"
                  :value="$t('accounts.kind.' + hint.kind)"
                />
                <Fact :label="$t('accounts.facts.account')" :value="hint.label" mono />
                <Fact
                  v-if="hint.lastUsageAt"
                  :label="$t('accounts.facts.lastUsed')"
                  :value="formatDate(hint.lastUsageAt)"
                />
                <Fact
                  v-else-if="hint.hint === 'unusedAdminIntegration'"
                  :label="$t('accounts.facts.lastUsed')"
                  :value="$t('accounts.facts.never')"
                />
                <Fact
                  v-if="hint.accessKeyCount !== undefined"
                  :label="$t('accounts.facts.apiKeys')"
                  :value="String(hint.accessKeyCount)"
                />
                <Fact
                  v-if="hint.createdAt"
                  :label="$t('accounts.facts.created')"
                  :value="formatDate(hint.createdAt)"
                />
              </dl>
            </div>
            <Button
              v-if="hint.adminUrl"
              as-child
              variant="ghost"
              size="icon"
              class="size-7 shrink-0"
              :title="$t('accounts.openInShopware')"
            >
              <a :href="hint.adminUrl" target="_blank" rel="noopener noreferrer">
                <icon-fa6-solid:arrow-up-right-from-square class="size-3" />
              </a>
            </Button>
          </div>
        </div>
      </section>

      <!-- History -->
      <section class="space-y-2">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <h2 class="text-base font-semibold">{{ $t("accounts.history") }}</h2>
          <div class="flex items-center gap-3">
            <span v-if="data.lastSyncedAt" class="text-xs text-muted-foreground">
              {{ $t("accounts.lastSynced", { time: formatDateTime(data.lastSyncedAt) }) }}
            </span>
            <div class="flex flex-wrap gap-1 rounded-lg border bg-muted/50 p-1">
              <button
                v-for="f in filters"
                :key="f.value"
                :class="[
                  'rounded-md px-3 py-1 text-sm font-medium transition-colors',
                  historyFilter === f.value
                    ? 'bg-background text-foreground shadow-sm'
                    : 'text-muted-foreground hover:text-foreground',
                ]"
                @click="historyFilter = f.value"
              >
                {{ f.label }}
              </button>
            </div>
          </div>
        </div>

        <EmptyState
          v-if="!filteredEvents.length"
          :icon="IconClock"
          :title="$t('accounts.noHistory')"
          size="sm"
        />

        <div v-else class="space-y-2">
          <div
            v-for="event in filteredEvents"
            :key="event.id"
            :class="[
              'flex items-start gap-3 rounded-xl border px-4 py-3',
              event.acknowledgedAt ? 'opacity-60' : '',
            ]"
          >
            <StatusIcon
              v-if="event.level !== 'info'"
              :status="event.level"
              class="mt-0.5 shrink-0"
            />
            <icon-fa6-solid:circle-info
              v-else
              class="mt-1 size-3.5 shrink-0 text-muted-foreground"
            />

            <div class="min-w-0 flex-1">
              <div class="text-sm">{{ translateAccountChange(event) }}</div>
              <AccountFacts :entry="event" :detected="event.detectedAt" class="mt-1.5" />
              <div
                v-if="event.acknowledgedAt"
                class="mt-1 flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground"
              >
                <icon-fa6-solid:check class="size-2.5 text-success" />
                <span v-if="event.acknowledgedBy">
                  {{ $t("accounts.acknowledgedBy", { name: event.acknowledgedBy }) }}
                </span>
                <span v-else>
                  {{
                    $t("accounts.acknowledgedAt", { time: formatDateTime(event.acknowledgedAt) })
                  }}
                </span>
                <span v-if="event.acknowledgeNote" class="italic">
                  &ldquo;{{ event.acknowledgeNote }}&rdquo;
                </span>
              </div>
            </div>
          </div>
        </div>
      </section>
    </template>

    <Dialog v-model:open="acknowledgeOpen">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {{
              pending.length > 1
                ? $t("accounts.acknowledgeManyTitle", { count: pending.length })
                : $t("accounts.acknowledgeTitle")
            }}
          </DialogTitle>
          <DialogDescription>
            {{
              pending.length > 1
                ? $t("accounts.acknowledgeManyBody")
                : $t("accounts.acknowledgeBody")
            }}
          </DialogDescription>
        </DialogHeader>

        <div v-if="pending.length === 1" class="rounded-lg border bg-muted/30 px-3 py-2">
          <div class="text-sm">{{ translateAccountChange(pending[0]) }}</div>
          <AccountFacts :entry="pending[0]" class="mt-2" />
        </div>
        <template v-else-if="pending.length > 1">
          <p v-if="pendingCritical" class="text-sm font-medium text-destructive">
            {{
              $t("accounts.acknowledgeManyCritical", { count: pendingCritical }, pendingCritical)
            }}
          </p>
          <ul class="max-h-64 space-y-2 overflow-y-auto rounded-lg border bg-muted/30 px-3 py-2">
            <li v-for="finding in pending" :key="finding.id" class="flex items-start gap-2 text-sm">
              <StatusIcon :status="finding.level" class="mt-0.5 shrink-0" />
              <span class="min-w-0 break-words">{{ translateAccountChange(finding) }}</span>
            </li>
          </ul>
        </template>

        <div class="space-y-2">
          <Label for="acknowledge-note">{{ $t("accounts.acknowledgeNote") }}</Label>
          <Textarea
            id="acknowledge-note"
            v-model="note"
            :maxlength="500"
            :placeholder="$t('accounts.acknowledgeNotePlaceholder')"
          />
        </div>

        <DialogFooter>
          <Button variant="outline" :disabled="submitting" @click="acknowledgeOpen = false">
            {{ $t("common.cancel") }}
          </Button>
          <Button :disabled="submitting" @click="submitAcknowledge">
            {{ $t("accounts.acknowledgeSubmit") }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute } from "vue-router";
import { useI18n } from "vue-i18n";

import {
  acknowledgeEnvironmentAccountEvent,
  acknowledgeEnvironmentAccountEvents,
  getEnvironmentAccounts,
  type AccountEvent,
  type AccountFinding,
  type EnvironmentAccounts,
} from "@/api/generated";
import { MAX_ACKNOWLEDGE_BATCH } from "@/helpers/accountFindings";
import { apiErrorMessage, requireMutation } from "@/helpers/apiError";
import { formatDate, formatDateTime } from "@/helpers/formatter";
import { translateAccountChange, translateAccountHint } from "@/helpers/i18n";
import { useAlert } from "@/composables/useAlert";
import { useEnvironmentDetail } from "@/composables/useEnvironmentDetail";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import EmptyState from "@/components/EmptyState.vue";
import StatCard from "@/components/StatCard.vue";
import StatusIcon from "@/components/StatusIcon.vue";
import AccountFacts from "@/components/accounts/AccountFacts.vue";
import Fact from "@/components/accounts/Fact.vue";
import IconClock from "~icons/fa6-solid/clock-rotate-left";
import IconCircleXmark from "~icons/fa6-solid/circle-xmark";
import IconCircleInfo from "~icons/fa6-solid/circle-info";
import IconLightbulb from "~icons/fa6-solid/lightbulb";
import IconUserShield from "~icons/fa6-solid/user-shield";
import IconShieldCheck from "~icons/fa6-solid/shield-halved";

const route = useRoute();
const { t } = useI18n();
const { info, warning, error } = useAlert();
const { environment, loadEnvironment } = useEnvironmentDetail();

const data = ref<EnvironmentAccounts | null>(null);
const loading = ref(true);
const submitting = ref(false);
const acknowledgeOpen = ref(false);
const pending = ref<AccountFinding[]>([]);
const selected = ref(new Set<string>());
const note = ref("");
const historyFilter = ref<"all" | "findings" | "info">("all");
const loadFailed = ref(false);

const filters = [
  { label: t("common.all"), value: "all" as const },
  { label: t("accounts.filterFindings"), value: "findings" as const },
  { label: t("accounts.filterInfo"), value: "info" as const },
];

function environmentId(): number {
  return Number(route.params.environmentId);
}

const settingsRoute = computed(() => ({
  name: "account.environments.edit",
  params: { environmentId: environmentId() },
}));

const counts = computed(() => {
  const findings = data.value?.openFindings ?? [];
  return {
    red: findings.filter((f) => f.level === "red").length,
    yellow: findings.filter((f) => f.level === "yellow").length,
  };
});

// Selecting a single finding is what its own button is for.
const selectable = computed(() => (data.value?.openFindings.length ?? 0) > 1);

const selectedFindings = computed(() =>
  (data.value?.openFindings ?? []).filter((f) => selected.value.has(selectionKey(f))),
);

const selectionFull = computed(() => selectedFindings.value.length >= MAX_ACKNOWLEDGE_BATCH);

const allSelected = computed(
  () =>
    selectionFull.value || selectedFindings.value.length === (data.value?.openFindings.length ?? 0),
);

const pendingCritical = computed(() => pending.value.filter((f) => f.level === "red").length);

// The revision is part of the key, so a finding that changed on reload drops
// out of the selection instead of being confirmed in a state nobody ticked.
function selectionKey(finding: AccountFinding): string {
  return `${finding.id}:${finding.revision}`;
}

function toggleFinding(finding: AccountFinding) {
  const key = selectionKey(finding);
  if (!selected.value.delete(key)) selected.value.add(key);
}

function toggleAll() {
  selected.value = allSelected.value
    ? new Set()
    : new Set((data.value?.openFindings ?? []).slice(0, MAX_ACKNOWLEDGE_BATCH).map(selectionKey));
}

const filteredEvents = computed(() => {
  const events = data.value?.events ?? [];
  if (historyFilter.value === "info") return events.filter((e) => e.level === "info");
  if (historyFilter.value !== "findings") return events;

  // "Needs review" has to mean the same thing as the list above it: an
  // acknowledged finding is history, not something still waiting.
  //
  // The history comes back capped at the newest hundred events while open
  // findings are returned in full, so a finding older than that cap is listed
  // above and would otherwise be missing here -- leaving the filter empty while
  // the page plainly says something needs review.
  const seen = new Set(events.map((e) => e.id));
  const missing: AccountEvent[] = (data.value?.openFindings ?? [])
    .filter((f) => !seen.has(f.id))
    // An open finding carries no acknowledgement fields by definition, so the
    // history shape is just the finding without its check id.
    .map(({ checkId: _checkId, ...rest }) => rest);
  return [...events.filter((e) => e.level !== "info" && !e.acknowledgedAt), ...missing].sort(
    (a, b) => b.detectedAt.localeCompare(a.detectedAt),
  );
});

// Monotonic request counter. Comparing the environment id alone misses two
// loads for the *same* environment -- this view reloads after a confirmation
// while the route watcher may fire too -- where the older response can still
// land last and overwrite the newer one.
let loadSequence = 0;

async function load() {
  const requestedId = environmentId();
  const sequence = ++loadSequence;
  loading.value = true;
  loadFailed.value = false;
  try {
    // The generated client reports failures through `error` and does not
    // throw, so ignoring that field would leave a blank tab on a server or
    // network error.
    const { data: result, error: apiError } = await getEnvironmentAccounts({
      path: { environmentId: requestedId },
    });

    // The layout reuses this page across environments, so a slower request can
    // land last. Dropping superseded responses keeps one from replacing the
    // current findings -- and from copying a stale count into the badge.
    if (sequence !== loadSequence || requestedId !== environmentId()) return;

    if (apiError) {
      loadFailed.value = true;
      error(apiErrorMessage(apiError, t("accounts.loadFailed")));
      return;
    }

    data.value = result ?? null;
    syncBadge(requestedId);
  } catch (err) {
    loadFailed.value = true;
    error(err instanceof Error ? err.message : String(err));
  } finally {
    if (sequence === loadSequence) loading.value = false;
  }
}

function openAcknowledge(findings: AccountFinding[]) {
  pending.value = findings;
  note.value = "";
  acknowledgeOpen.value = true;
}

// Counts route changes. The environment id alone misses a reader who left and
// came back: the id matches again, but dialog and selection are new. Sync, so
// a response landing right after the navigation already sees the new count.
let visit = 0;
watch(
  () => route.params.environmentId,
  () => visit++,
  { flush: "sync" },
);

// Dialog, selection and success message belong to the visit that submitted. A
// reader who is back on that environment still needs the list and the header
// without what was just confirmed.
async function leftSince(submittedVisit: number, submittedFor: number): Promise<boolean> {
  if (visit === submittedVisit) return false;
  if (environmentId() === submittedFor) {
    await load();
    await loadEnvironment(true);
  }
  return true;
}

async function submitAcknowledge() {
  if (pending.value.length > 1) return submitAcknowledgeMany(pending.value);

  const [finding] = pending.value;
  if (!finding) return;

  const submittedFor = environmentId();
  const submittedVisit = visit;
  submitting.value = true;
  try {
    const result = await acknowledgeEnvironmentAccountEvent({
      path: { environmentId: submittedFor, eventId: finding.id },
      // The revision pins the state shown on screen. A scrape can refresh the
      // finding with a worse one in the meantime, and the backend rejects a
      // confirmation of the older view rather than closing it unread.
      body: { note: note.value.trim() || undefined, revision: finding.revision },
    });
    if (result.response?.status === 409) {
      if (!(await leftSince(submittedVisit, submittedFor))) {
        acknowledgeOpen.value = false;
        pending.value = [];
        await load();
      }
      // Failures are reported even after leaving: nothing was confirmed.
      error(t("accounts.acknowledgeStale"));
      return;
    }
    requireMutation(result, t("accounts.acknowledgeFailed"));
    if (await leftSince(submittedVisit, submittedFor)) return;
    acknowledgeOpen.value = false;
    pending.value = [];
    await load();
    // The backend queues a scrape to recompute the status; this reload picks up
    // whatever has already landed. The scrape may not have committed yet, so
    // the message says the status follows rather than claiming it is done --
    // the same promise the manual refresh makes.
    await loadEnvironment(true);
    if (visit !== submittedVisit) return;
    info(t("accounts.acknowledged"));
  } catch (err) {
    error(err instanceof Error ? err.message : t("accounts.acknowledgeFailed"));
  } finally {
    submitting.value = false;
  }
}

// One request for the whole selection, so the shop is scraped once rather than
// once per finding.
async function submitAcknowledgeMany(findings: AccountFinding[]) {
  const submittedFor = environmentId();
  const submittedVisit = visit;
  submitting.value = true;
  try {
    const result = await acknowledgeEnvironmentAccountEvents({
      path: { environmentId: submittedFor },
      body: {
        events: findings.map(({ id, revision }) => ({ id, revision })),
        note: note.value.trim() || undefined,
      },
    });
    requireMutation(result, t("accounts.acknowledgeFailed"));
    if (await leftSince(submittedVisit, submittedFor)) return;
    const { acknowledged = 0, skipped = 0 } = result.data ?? {};
    acknowledgeOpen.value = false;
    pending.value = [];
    selected.value = new Set();
    await load();
    await loadEnvironment(true);
    if (visit !== submittedVisit) return;
    // Only one alert is visible at a time, so a partial result is one message.
    // Skipped findings that still need a review are back in the list.
    if (skipped) {
      warning(t("accounts.acknowledgedPartly", { acknowledged, skipped }));
    } else {
      info(t("accounts.acknowledgedMany", { count: acknowledged }));
    }
  } catch (err) {
    // Findings confirmed before the failure stay confirmed, so the list, the
    // dialog and the header have to catch up. The rest stays ready for a retry.
    if (!(await leftSince(submittedVisit, submittedFor))) {
      await load();
      if (visit === submittedVisit) {
        if (loadFailed.value) {
          // The list cannot say what was confirmed, and a retry would report
          // those findings as skipped.
          acknowledgeOpen.value = false;
          pending.value = [];
          selected.value = new Set();
        } else {
          const open = new Set((data.value?.openFindings ?? []).map(selectionKey));
          pending.value = pending.value.filter((f) => open.has(selectionKey(f)));
          if (!pending.value.length) acknowledgeOpen.value = false;
          await loadEnvironment(true);
        }
      }
    }
    error(err instanceof Error ? err.message : t("accounts.acknowledgeFailed"));
  } finally {
    submitting.value = false;
  }
}

// Keep the tab badge in step with what this view just changed, without
// re-fetching the whole environment.
function syncBadge(forEnvironmentId: number) {
  // The shared environment is loaded by its own request. If that one is still
  // in flight -- or failed -- it can still hold the previous environment,
  // and writing these numbers into it would leave that header showing another
  // environment's findings.
  if (!environment.value || environment.value.id !== forEnvironmentId) return;
  if (!data.value) return;
  environment.value = {
    ...environment.value,
    openAccountFindings: data.value.openFindings.length,
    accountMonitoringEnabled: data.value.enabled,
    // The monitoring state travels too. A successful response can still report
    // an unsupported endpoint or a failed read, and without this the overview
    // card would keep its stale "ok" and claim an all-clear.
    accountMonitoringState: monitoringState(data.value),
  };
}

/** Mirrors the backend's state derivation for the locally refreshed copy. */
function monitoringState(d: EnvironmentAccounts): string {
  if (!d.enabled) return "off";
  if (!d.supported) return "unsupported";
  if (d.lastError) return "error";
  if (!d.baselineAt) return "pending";
  return "ok";
}

watch(
  () => route.params.environmentId,
  () => {
    // The layout reuses this component, so a half-finished acknowledgement must
    // not survive the switch -- submitting it would send the previous
    // environment's event id with the new environment's id.
    acknowledgeOpen.value = false;
    pending.value = [];
    selected.value = new Set();
    note.value = "";
    return load();
  },
  { immediate: true },
);
</script>
