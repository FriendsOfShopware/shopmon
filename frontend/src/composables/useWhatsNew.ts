import { computed, ref, shallowRef } from "vue";
import type { WhatsNewEntry } from "@/data/whatsNew";

const STORAGE_KEY = "shopmon-whats-new";

const isOpen = ref(false);
const entries = shallowRef<WhatsNewEntry[]>([]);
const lastSeenId = ref<string | null>(null);
/** Entries that were new when the panel was last opened. */
const newIds = ref<string[]>([]);
let loading: Promise<void> | undefined;

const unseenIds = computed(() => {
  // An unknown id gives -1, which slices to nothing new below.
  const seenIndex = entries.value.findIndex((entry) => entry.id === lastSeenId.value);
  return entries.value.slice(0, Math.max(seenIndex, 0)).map((entry) => entry.id);
});
const hasUnseen = computed(() => unseenIds.value.length > 0);

// The texts are only needed here and in the panel, so they stay out of the
// entry chunk.
function load(): Promise<void> {
  loading ??= import("@/data/whatsNew").then(
    ({ whatsNewEntries }) => {
      lastSeenId.value = readLastSeen();
      if (!lastSeenId.value) {
        // A new account or browser: the whole app is new, so nothing stands out.
        markAsSeen(whatsNewEntries[0].id);
      }
      entries.value = whatsNewEntries;
    },
    () => {
      // Offline or a new deployment: no dot, and the next call tries again.
      loading = undefined;
    },
  );
  return loading;
}

async function open() {
  try {
    // The footer shows the panel. Loading it here first keeps the dot, and lets
    // the next click try again, when the download fails.
    await Promise.all([load(), import("@/components/layout/WhatsNewPanel.vue")]);
  } catch {
    return;
  }
  newIds.value = unseenIds.value;
  if (entries.value[0]) markAsSeen(entries.value[0].id);
  isOpen.value = true;
}

function close() {
  isOpen.value = false;
}

function readLastSeen(): string | null {
  try {
    return localStorage.getItem(STORAGE_KEY);
  } catch {
    return null;
  }
}

function markAsSeen(id: string) {
  lastSeenId.value = id;
  try {
    localStorage.setItem(STORAGE_KEY, id);
  } catch {
    // Storage is unavailable: the entries count as seen until the next reload.
  }
}

export function useWhatsNew() {
  return { isOpen, newIds, hasUnseen, load, open, close };
}
