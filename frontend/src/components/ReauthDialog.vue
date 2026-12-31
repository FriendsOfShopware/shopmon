<template>
  <Dialog :open="reauthRequired" @update:open="(open: boolean) => !open && close()">
    <DialogContent data-testid="reauth-dialog">
      <DialogHeader>
        <div class="flex items-start gap-3">
          <icon-fa6-solid:shield-halved class="mt-0.5 size-5 shrink-0 text-primary" />
          <DialogTitle>{{ $t("reauth.title") }}</DialogTitle>
        </div>
        <DialogDescription>{{ $t("reauth.description") }}</DialogDescription>
      </DialogHeader>

      <form class="flex flex-col gap-3" @submit.prevent="confirmWithPassword">
        <Label for="reauth-password">{{ $t("common.password") }}</Label>
        <PasswordInput
          id="reauth-password"
          v-model="password"
          autocomplete="current-password"
          data-testid="reauth-password"
        />
        <p v-if="errorMessage" class="text-sm text-destructive" data-testid="reauth-error">
          {{ errorMessage }}
        </p>
        <Button type="submit" :disabled="busy || !password" data-testid="reauth-confirm">
          {{ $t("reauth.confirm") }}
        </Button>
      </form>

      <Button
        variant="outline"
        :disabled="busy"
        data-testid="reauth-passkey"
        @click="confirmWithPasskey"
      >
        <icon-fa6-solid:key class="mr-1.5 size-3.5" />
        {{ $t("reauth.usePasskey") }}
      </Button>

      <DialogFooter class="sm:justify-between">
        <Button
          variant="link"
          class="px-0"
          :disabled="busy"
          data-testid="reauth-sign-in"
          @click="signInAgain"
        >
          {{ $t("reauth.otherMethod") }}
        </Button>
        <Button variant="ghost" :disabled="busy" @click="close">{{ $t("common.cancel") }}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import type { startAuthentication } from "@simplewebauthn/browser";
import { ref } from "vue";
import { useI18n } from "vue-i18n";
import { useRouter } from "vue-router";

import PasswordInput from "@/components/PasswordInput.vue";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { resetAccountEnvironments } from "@/composables/useAccountEnvironments";
import { resetAccountShops } from "@/composables/useAccountShops";
import { useAlert } from "@/composables/useAlert";
import { useReauth } from "@/composables/useReauth";
import { useReturnUrl } from "@/composables/useReturnUrl";
import { clearSession, fetchSession, useSession } from "@/composables/useSession";
import {
  getSession,
  getToken,
  passkeyLogin,
  passkeyLoginOptions,
  revokeSession,
  setToken,
  signInEmail,
  signOut,
} from "@/helpers/api";

const { reauthRequired, dismiss } = useReauth();
const { setReturnUrl } = useReturnUrl();
const { session } = useSession();
const { t } = useI18n();
const alert = useAlert();
const router = useRouter();

const password = ref("");
const busy = ref(false);
const errorMessage = ref("");

function close() {
  password.value = "";
  errorMessage.value = "";
  dismiss();
}

// Swaps in the fresh session from signing in again, without leaving the page,
// so whatever the user typed stays where it is. The new session must belong to
// the same user: a passkey prompt can offer passkeys of other accounts.
async function adoptFreshToken(token: string): Promise<boolean> {
  const previousToken = getToken();
  const previous = session.value;
  setToken(token);
  const { data } = await getSession();
  if (!previous || data?.user?.id !== previous.user.id) {
    await signOut().catch(() => undefined);
    setToken(previousToken);
    errorMessage.value = t("reauth.otherAccount");
    return false;
  }
  // The old session is no longer needed, so end it instead of leaving it around.
  await revokeSession({ body: { sessionId: previous.session.id } }).catch(() => undefined);
  // Refresh the session in place: clearing it first would unmount the page and
  // drop the user's input.
  await fetchSession();
  close();
  alert.success(t("reauth.done"));
  return true;
}

async function confirmWithPassword() {
  const email = session.value?.user.email;
  if (!email || !password.value) return;
  busy.value = true;
  errorMessage.value = "";
  try {
    const { data, error } = await signInEmail({ body: { email, password: password.value } });
    if (error || !data?.token) {
      errorMessage.value = t("reauth.wrongPassword");
      return;
    }
    await adoptFreshToken(data.token);
  } finally {
    busy.value = false;
  }
}

async function confirmWithPasskey() {
  busy.value = true;
  errorMessage.value = "";
  try {
    // Loads the passkey library while the options are fetched.
    const webauthn = import("@simplewebauthn/browser");
    const { data: optionsData, error: optionsError } = await passkeyLoginOptions();
    if (optionsError || !optionsData) {
      errorMessage.value = t("auth.failedSignInPasskey");
      return;
    }
    const { options, challengeKey } = optionsData as {
      options: { publicKey: Parameters<typeof startAuthentication>[0]["optionsJSON"] };
      challengeKey: string;
    };
    const { startAuthentication: start } = await webauthn;
    const assertion = await start({ optionsJSON: options.publicKey });
    const { data, error } = await passkeyLogin({ body: { challengeKey, ...assertion } });
    const token = (data as { token?: string } | undefined)?.token;
    if (error || !token) {
      errorMessage.value = t("auth.passkeyNeedsVerification");
      return;
    }
    await adoptFreshToken(token);
  } catch (e: unknown) {
    errorMessage.value =
      e instanceof Error && e.name === "NotAllowedError"
        ? t("auth.passkeyNeedsVerification")
        : e instanceof Error
          ? e.message
          : String(e);
  } finally {
    busy.value = false;
  }
}

// Fallback for accounts that sign in with GitHub or SSO: this leaves the page.
async function signInAgain() {
  const returnTo = router.currentRoute.value.fullPath;
  close();
  try {
    await signOut();
  } catch {
    /* the session is dropped locally either way */
  }
  setToken(null);
  clearSession();
  resetAccountShops();
  resetAccountEnvironments();
  await router.push({ name: "account.login" });
  // Opening the login page resets the return URL, so set it afterwards to
  // bring the user straight back to where they were once they have signed in.
  setReturnUrl(returnTo);
}

defineExpose({ signInAgain, confirmWithPassword, confirmWithPasskey, password });
</script>
