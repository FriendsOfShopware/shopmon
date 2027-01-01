import { computed, onScopeDispose, ref, watch } from "vue";

/**
 * The current time in milliseconds, updated every `intervalMs`. The timer
 * stops when the component that uses it is unmounted.
 */
export function useClock(intervalMs = 30_000) {
  const now = ref(Date.now());
  const timer = setInterval(() => (now.value = Date.now()), intervalMs);
  onScopeDispose(() => clearInterval(timer));
  return now;
}

/**
 * Like useClock, but on the server's clock: `serverTime` is a time the server
 * reported, and the browser's offset from it is applied. Falls back to the
 * browser's clock while no server time is known.
 */
export function useServerClock(serverTime: () => string | undefined, intervalMs = 30_000) {
  const now = useClock(intervalMs);
  const offset = ref(0);
  watch(
    serverTime,
    (time) => {
      const parsed = time ? Date.parse(time) : Number.NaN;
      offset.value = Number.isNaN(parsed) ? 0 : parsed - Date.now();
    },
    { immediate: true },
  );
  return computed(() => now.value + offset.value);
}
