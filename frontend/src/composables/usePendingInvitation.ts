// Remembers the invitation a person signed up from. Email confirmation usually
// opens in another tab, which loses the in-memory return URL, so the first
// sign-in in this browser picks the invitation up from here and accepts it.
const PENDING_INVITATION_KEY = "shopmon-pending-invitation";

export function savePendingInvitation(invitationId: string) {
  try {
    localStorage.setItem(PENDING_INVITATION_KEY, invitationId);
  } catch {
    // Storage may be unavailable (private mode); the email link still works.
  }
}

export function takePendingInvitation(): string | null {
  try {
    const invitationId = localStorage.getItem(PENDING_INVITATION_KEY);
    localStorage.removeItem(PENDING_INVITATION_KEY);
    return invitationId;
  } catch {
    return null;
  }
}
