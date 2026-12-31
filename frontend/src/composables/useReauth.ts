import { ref } from "vue";

// The API marks a 403 that signing in again can fix with this header. It
// guards sensitive actions, such as changing how a user signs in or deleting
// an organization, which need a sign-in from the last few minutes.
export const REAUTH_HEADER = "X-Shopmon-Reauth-Required";

const reauthRequired = ref(false);

/** True when the API refused an action until the user signs in again. */
export function isReauthResponse(response: Response | undefined | null): boolean {
  return response?.status === 403 && response.headers.get(REAUTH_HEADER) === "1";
}

/** Opens the shared "sign in again" dialog when the response asks for it. */
export function flagReauthResponse(response: Response): Response {
  if (isReauthResponse(response)) {
    reauthRequired.value = true;
  }
  return response;
}

export function useReauth() {
  return {
    reauthRequired,
    dismiss() {
      reauthRequired.value = false;
    },
  };
}
