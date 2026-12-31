import { ref } from "vue";

// Shared state for the return URL after login. It is mirrored in
// sessionStorage so it survives the full page loads of GitHub and SSO sign-in.
const STORAGE_KEY = "shopmon_return_url";

function readStored(): string | null {
  if (import.meta.env.SSR) return null;
  return sessionStorage.getItem(STORAGE_KEY);
}

function writeStored(url: string | null) {
  if (import.meta.env.SSR) return;
  if (url) {
    sessionStorage.setItem(STORAGE_KEY, url);
  } else {
    sessionStorage.removeItem(STORAGE_KEY);
  }
}

const returnUrl = ref<string | null>(readStored());

export function useReturnUrl() {
  function setReturnUrl(url: string | null) {
    returnUrl.value = url;
    writeStored(url);
  }

  function getReturnUrl(): string | null {
    return returnUrl.value;
  }

  function clearReturnUrl() {
    returnUrl.value = null;
    writeStored(null);
  }

  return {
    returnUrl,
    setReturnUrl,
    getReturnUrl,
    clearReturnUrl,
  };
}
