import { ref } from "vue";
import { getAccountShops, type AccountShop } from "@/api/generated";
import { cachedLoad, orgCacheKey, readCache } from "@/helpers/swrCache";

const cachedShops = readCache<AccountShop[]>(orgCacheKey("shops"));
const shops = ref<AccountShop[]>(cachedShops ?? []);
const _fetched = ref(false);
// True once there is something to show: a cached list or the server's answer.
const loaded = ref(cachedShops !== undefined);
let _pending: Promise<AccountShop[]> | null = null;
let _pendingKey: string | null = null;
// Bumped by every new request and by reset, so an answer for an organization
// the user has left cannot overwrite the current list.
let _generation = 0;

export function fetchAccountShops(options: { force?: boolean } = {}): Promise<AccountShop[]> {
  const key = orgCacheKey("shops");
  if (_pending && !options.force && _pendingKey === key) {
    return _pending;
  }
  const generation = ++_generation;
  _pendingKey = key;

  // Shows the cached list at once, then the server's answer.
  _pending = cachedLoad(
    // A superseded request files its answer under the org it started for.
    () => (generation === _generation ? orgCacheKey("shops") : key),
    () => getAccountShops(),
    (data) => {
      if (generation !== _generation) return;
      shops.value = data;
      loaded.value = true;
    },
  ).then(() => {
    if (generation === _generation) {
      loaded.value = true;
      _fetched.value = true;
      _pending = null;
      _pendingKey = null;
    }
    return shops.value;
  });
  const pending = _pending;
  return pending;
}

export function resetAccountShops(): void {
  _generation++;
  _fetched.value = false;
  _pending = null;
  _pendingKey = null;
  shops.value = [];
  loaded.value = false;
}

export function useAccountShops() {
  if (!_fetched.value) {
    void fetchAccountShops();
  }
  return { shops, loaded, fetchAccountShops, resetAccountShops };
}
