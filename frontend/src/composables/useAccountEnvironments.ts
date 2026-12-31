import { ref } from "vue";
import { getAccountEnvironments, type AccountEnvironment } from "@/api/generated";
import { cachedLoad, orgCacheKey, readCache } from "@/helpers/swrCache";

const cachedEnvironments = readCache<AccountEnvironment[]>(orgCacheKey("environments"));
const environments = ref<AccountEnvironment[]>(cachedEnvironments ?? []);
const _fetched = ref(false);
// True once there is something to show: a cached list or the server's answer.
const loaded = ref(cachedEnvironments !== undefined);
let _pending: Promise<AccountEnvironment[]> | null = null;
let _pendingKey: string | null = null;
// Bumped by every new request and by reset, so an answer for an organization
// the user has left cannot overwrite the current list.
let _generation = 0;

export function fetchAccountEnvironments(
  options: { force?: boolean } = {},
): Promise<AccountEnvironment[]> {
  const key = orgCacheKey("environments");
  if (_pending && !options.force && _pendingKey === key) {
    return _pending;
  }
  const generation = ++_generation;
  _pendingKey = key;

  // Shows the cached list at once, then the server's answer.
  _pending = cachedLoad(
    // A superseded request files its answer under the org it started for.
    () => (generation === _generation ? orgCacheKey("environments") : key),
    () => getAccountEnvironments(),
    (data) => {
      if (generation !== _generation) return;
      environments.value = data;
      loaded.value = true;
    },
  ).then(() => {
    if (generation === _generation) {
      loaded.value = true;
      _fetched.value = true;
      _pending = null;
      _pendingKey = null;
    }
    return environments.value;
  });
  const pending = _pending;
  return pending;
}

export function resetAccountEnvironments(): void {
  _generation++;
  _fetched.value = false;
  _pending = null;
  _pendingKey = null;
  environments.value = [];
  loaded.value = false;
}

export function useAccountEnvironments() {
  if (!_fetched.value) {
    void fetchAccountEnvironments();
  }
  return { environments, loaded, fetchAccountEnvironments, resetAccountEnvironments };
}
