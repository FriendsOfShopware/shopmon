import { requireMutation } from "@/helpers/apiError";
import { ref, computed, watch } from "vue";
import { getToken } from "../helpers/api";
import { readCache, removeCache, setCacheOrganization, writeCache } from "@/helpers/swrCache";
import { getSession, setActiveOrganization as apiSetActiveOrganization } from "@/api/generated";

interface SessionUser {
  id: string;
  name: string;
  email: string;
  emailVerified: boolean;
  image: string | null;
  role: string;
  notifications?: string[];
}

interface SessionInfo {
  id: string;
  userId: string;
  expiresAt: string;
  activeOrganizationId: string | null;
  impersonatedBy?: string;
  token?: string;
}

export interface SessionData {
  user: SessionUser;
  session: SessionInfo;
}

const SESSION_CACHE_KEY = "session";

// Start from the last known session so a reload renders at once instead of
// waiting a round trip; fetchSession() revalidates it in the background.
const cachedSession = getToken() ? (readCache<SessionData>(SESSION_CACHE_KEY) ?? null) : null;
const session = ref<SessionData | null>(cachedSession);
const loading = ref(cachedSession === null);
const _fetched = ref(false);

watch(
  () => session.value?.session.activeOrganizationId ?? null,
  (organizationId) => setCacheOrganization(organizationId),
  { immediate: true, flush: "sync" },
);

/** True when the current session value came from the cache and is not yet confirmed. */
export function hasCachedSession(): boolean {
  return cachedSession !== null && !_fetched.value;
}
let _pending: Promise<SessionData | null> | null = null;

export async function fetchSession(): Promise<SessionData | null> {
  if (_pending) {
    return _pending;
  }

  const token = getToken();
  if (!token) {
    session.value = null;
    loading.value = false;
    _fetched.value = true;
    return null;
  }

  loading.value = true;
  _pending = getSession().then(({ data, error, response }) => {
    if (data?.user) {
      session.value = data as SessionData;
      writeCache(SESSION_CACHE_KEY, data);
    } else if (!error || response?.status === 401 || response?.status === 403) {
      session.value = null;
      removeCache(SESSION_CACHE_KEY);
    } else if (!hasCachedSession()) {
      // A server error with nothing cached: treat as signed out, as before.
      session.value = null;
    }
    loading.value = false;
    _fetched.value = true;
    _pending = null;
    return session.value;
  });
  return _pending;
}

export async function setActiveOrganization(organizationId: string): Promise<void> {
  requireMutation(
    await apiSetActiveOrganization({
      body: { organizationId },
    }),
    "Failed to switch organization. Check your membership and try again.",
  );
  _fetched.value = false;
  _pending = null;
  await fetchSession();
}

export function useSession() {
  if (!_fetched.value) {
    void fetchSession();
  }

  const activeOrganizationId = computed(() => session.value?.session.activeOrganizationId ?? null);

  return { session, loading, fetchSession, activeOrganizationId, setActiveOrganization };
}

export function clearSession() {
  session.value = null;
  removeCache(SESSION_CACHE_KEY);
}
