import { ref } from "vue";
import { getInstanceConfig, type InstanceConfig } from "@/api/generated";
import { readCache, writeCache } from "@/helpers/swrCache";

const CACHE_KEY = "instance-config";

// Seeded from the cache so the first navigation does not wait for the server;
// the first load() still refreshes it in the background.
const config = ref<InstanceConfig | null>(readCache<InstanceConfig>(CACHE_KEY) ?? null);
let fetchPromise: Promise<void> | null = null;
let revalidated = false;

function fetchConfig(): Promise<void> {
  fetchPromise ??= getInstanceConfig()
    .then(({ data }) => {
      if (data) {
        config.value = data;
        writeCache(CACHE_KEY, data);
      }
    })
    .finally(() => {
      fetchPromise = null;
      revalidated = true;
    });
  return fetchPromise;
}

export function useInstanceConfig() {
  async function load() {
    if (config.value) {
      if (!revalidated && !fetchPromise) void fetchConfig();
      return;
    }
    await fetchConfig();
  }

  return { config, load };
}
