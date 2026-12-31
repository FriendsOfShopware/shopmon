// Stale-while-revalidate cache for API reads, kept in localStorage.
//
// The server is far away for many users (Frankfurt), so every request costs a
// full round trip. Pages show the last known answer at once and refresh it in
// the background. The cache belongs to the signed-in token: setToken() clears
// it, so another account on the same browser never sees it.

const PREFIX = "shopmon-cache:";
// Bump when a cached response shape changes in a way old entries would break.
const VERSION = 1;
// Skip entries that would crowd localStorage (its quota is about 5 MB).
const MAX_ENTRY_BYTES = 512 * 1024;

interface Entry<T> {
  v: number;
  at: number;
  data: T;
}

function storage(): Storage | null {
  if (import.meta.env.SSR) return null;
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

// Organization whose data the org-scoped keys refer to; useSession keeps it
// in step with the session.
let activeOrganization: string | null = null;

export function setCacheOrganization(organizationId: string | null): void {
  activeOrganization = organizationId;
}

/** Cache key for data that belongs to the active organization. */
export function orgCacheKey(name: string): string {
  return `${activeOrganization ?? "none"}:${name}`;
}

export function readCache<T>(key: string): T | undefined {
  const raw = storage()?.getItem(PREFIX + key);
  if (!raw) return undefined;
  try {
    const entry = JSON.parse(raw) as Entry<T>;
    return entry.v === VERSION ? entry.data : undefined;
  } catch {
    return undefined;
  }
}

export function writeCache<T>(key: string, data: T): void {
  const store = storage();
  if (!store) return;
  try {
    const raw = JSON.stringify({ v: VERSION, at: Date.now(), data } satisfies Entry<T>);
    if (raw.length > MAX_ENTRY_BYTES) {
      store.removeItem(PREFIX + key);
      return;
    }
    store.setItem(PREFIX + key, raw);
  } catch {
    // Quota exceeded or private mode: caching is best effort.
  }
}

export function removeCache(key: string): void {
  storage()?.removeItem(PREFIX + key);
}

export function clearCache(): void {
  const store = storage();
  if (!store) return;
  for (let i = store.length - 1; i >= 0; i--) {
    const key = store.key(i);
    if (key?.startsWith(PREFIX)) store.removeItem(key);
  }
}

/**
 * `key` may be a function when it depends on state that can settle while the
 * request runs. Calls `apply` with the cached value at once (when there is one), then loads
 * fresh data and calls `apply` again. A failed load keeps the cached value.
 * Resolves with the fresh data, or undefined when the load failed.
 */
export async function cachedLoad<T>(
  key: string | (() => string),
  load: () => Promise<{ data?: T; error?: unknown }>,
  apply: (data: T, fromCache: boolean) => void,
): Promise<T | undefined> {
  const keyOf = typeof key === "function" ? key : () => key;
  const cached = readCache<T>(keyOf());
  if (cached !== undefined) apply(cached, true);
  const { data, error } = await load();
  if (error || data === undefined) return undefined;
  // A key function is read again here: a load started before the session was
  // known (see the router guard) files its answer under the session's org.
  writeCache(keyOf(), data);
  apply(data, false);
  return data;
}
