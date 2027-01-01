import { computed, ref } from "vue";
import { useSession } from "@/composables/useSession";

const STORAGE_KEY = "shopmon-onboarding";

/** The shop somebody connected in the guide without finishing it yet. */
export interface OnboardingProgress {
  organizationId: string;
  environmentId: number;
  name: string;
}

function read(): OnboardingProgress | null {
  try {
    const stored = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "null") as OnboardingProgress;
    return stored?.organizationId && stored.environmentId ? stored : null;
  } catch {
    return null;
  }
}

function write(value: OnboardingProgress | null) {
  progress.value = value;
  try {
    if (value) localStorage.setItem(STORAGE_KEY, JSON.stringify(value));
    else localStorage.removeItem(STORAGE_KEY);
  } catch {
    // Storage is unavailable: the guide just can't be picked up after a reload.
  }
}

const progress = ref<OnboardingProgress | null>(read());

/**
 * Remembers an unfinished guide so the dashboard can offer to continue it.
 * Only people who used the guide ever have something stored, so nobody with an
 * existing setup is asked to do anything.
 */
export function useOnboarding() {
  const { activeOrganizationId } = useSession();
  const unfinished = computed(() =>
    progress.value && progress.value.organizationId === activeOrganizationId.value
      ? progress.value
      : null,
  );
  return { unfinished, remember: write, forget: () => write(null) };
}
