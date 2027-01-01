import { onScopeDispose, ref } from "vue";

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
