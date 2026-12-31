<template>
  <Dialog :open="reauthRequired" @update:open="(open: boolean) => !open && dismiss()">
    <DialogContent data-testid="reauth-dialog">
      <DialogHeader>
        <div class="flex items-start gap-3">
          <icon-fa6-solid:shield-halved class="mt-0.5 size-5 shrink-0 text-primary" />
          <DialogTitle>{{ $t("reauth.title") }}</DialogTitle>
        </div>
        <DialogDescription>{{ $t("reauth.description") }}</DialogDescription>
      </DialogHeader>
      <DialogFooter>
        <Button variant="outline" @click="dismiss">{{ $t("common.cancel") }}</Button>
        <Button data-testid="reauth-sign-in" @click="signInAgain">
          {{ $t("reauth.signInAgain") }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import { useRouter } from "vue-router";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useReauth } from "@/composables/useReauth";
import { useReturnUrl } from "@/composables/useReturnUrl";
import { clearSession } from "@/composables/useSession";
import { setToken, signOut } from "@/helpers/api";

const { reauthRequired, dismiss } = useReauth();
const { setReturnUrl } = useReturnUrl();
const router = useRouter();

async function signInAgain() {
  const returnTo = router.currentRoute.value.fullPath;
  dismiss();
  try {
    await signOut();
  } catch {
    /* the session is dropped locally either way */
  }
  setToken(null);
  clearSession();
  await router.push({ name: "account.login" });
  // Opening the login page resets the return URL, so set it afterwards to
  // bring the user straight back to where they were once they have signed in.
  setReturnUrl(returnTo);
}

defineExpose({ signInAgain });
</script>
