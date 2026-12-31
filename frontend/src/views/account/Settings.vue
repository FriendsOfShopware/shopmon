<template>
  <div class="space-y-6">
    <h1 class="text-2xl font-bold tracking-tight">{{ $t("settings.title") }}</h1>

    <!-- Profile -->
    <CardSection
      :icon="IconUser"
      :title="$t('settings.profile')"
      :description="$t('settings.displayName')"
    >
      <div class="space-y-4">
        <div>
          <Label for="name">{{ $t("settings.displayName") }}</Label>
          <Input id="name" v-model="profileName" type="text" autocomplete="name" class="mt-1.5" />
        </div>
      </div>
      <div class="flex justify-end mt-4">
        <Button size="sm" @click="saveProfile">
          <icon-fa6-solid:floppy-disk class="mr-1.5 size-3.5" />
          {{ $t("common.save") }}
        </Button>
      </div>
    </CardSection>

    <!-- Email -->
    <CardSection
      :icon="IconEnvelope"
      :title="$t('settings.email')"
      :description="$t('settings.changeEmail')"
    >
      <div class="space-y-4">
        <div>
          <Label for="email">{{ $t("common.emailAddress") }}</Label>
          <Input
            id="email"
            v-model="emailAddress"
            type="email"
            autocomplete="email"
            class="mt-1.5"
          />
        </div>
        <div>
          <Label for="emailCurrentPassword">{{ $t("settings.currentPassword") }}</Label>
          <Input
            id="emailCurrentPassword"
            v-model="emailCurrentPassword"
            type="password"
            autocomplete="current-password"
            class="mt-1.5"
          />
        </div>
      </div>
      <div class="flex justify-end mt-4">
        <Button size="sm" @click="saveEmail">
          <icon-fa6-solid:floppy-disk class="mr-1.5 size-3.5" />
          {{ $t("common.save") }}
        </Button>
      </div>
    </CardSection>

    <!-- Password -->
    <CardSection
      :icon="IconLock"
      :title="$t('settings.password')"
      :description="$t('settings.changePassword')"
    >
      <div class="space-y-4">
        <div>
          <Label for="currentPassword">{{ $t("settings.currentPassword") }}</Label>
          <div class="mt-1.5">
            <Input
              id="currentPassword"
              v-model="currentPassword"
              type="password"
              autocomplete="current-password"
            />
          </div>
        </div>
        <div>
          <Label for="newPassword">{{ $t("settings.newPassword") }}</Label>
          <div class="mt-1.5">
            <PasswordInput id="newPassword" v-model="newPassword" autocomplete="new-password" />
          </div>
        </div>
        <div>
          <Label for="confirmPassword">{{ $t("settings.confirmNewPassword") }}</Label>
          <div class="mt-1.5">
            <PasswordInput
              id="confirmPassword"
              v-model="confirmPassword"
              autocomplete="new-password"
            />
          </div>
        </div>
      </div>
      <div class="flex justify-end mt-4">
        <Button size="sm" @click="savePassword">
          <icon-fa6-solid:floppy-disk class="mr-1.5 size-3.5" />
          {{ $t("common.save") }}
        </Button>
      </div>
    </CardSection>

    <!-- Connected Accounts -->
    <CardSection
      :icon="IconGithub"
      :title="$t('settings.connectedAccounts')"
      :description="$t('settings.connectedAccountsDesc')"
    >
      <div class="flex items-center justify-between rounded-xl border px-4 py-3">
        <div class="flex items-center gap-3">
          <div class="flex size-9 items-center justify-center rounded-lg bg-muted">
            <icon-fa6-brands:github class="size-4" />
          </div>
          <div>
            <div class="text-sm font-medium">{{ $t("home.openSourceGithub") }}</div>
            <div class="text-xs text-muted-foreground">
              {{
                connectedProviders.includes("github")
                  ? $t("settings.linked")
                  : $t("settings.notLinked")
              }}
            </div>
          </div>
        </div>
        <Button
          v-if="!connectedProviders.includes('github')"
          size="sm"
          variant="outline"
          @click="linkSocial('github')"
        >
          {{ $t("settings.linkGithub") }}
        </Button>
        <Button v-else size="sm" variant="destructive" @click="unlinkSocial('github')">
          {{ $t("settings.unlinkGithub") }}
        </Button>
      </div>
    </CardSection>

    <!-- Passkeys -->
    <CardSection :icon="IconPasskey" :title="$t('settings.passkeyDevices')">
      <template #action>
        <Button size="sm" @click="openPasskeyCreationModal">
          <icon-fa6-solid:plus class="mr-1.5 size-3" />
          {{ $t("settings.addDevice") }}
        </Button>
      </template>
      <EmptyState
        v-if="!passkeys?.length"
        :icon="IconPasskey"
        :title="$t('settings.noPasskeys')"
        size="sm"
      />
      <div v-else class="space-y-2">
        <div
          v-for="pk in passkeys"
          :key="pk.id"
          class="flex items-center justify-between rounded-xl border px-4 py-3"
        >
          <div>
            <div class="text-sm font-medium">{{ pk.name || $t("settings.unnamedPasskey") }}</div>
            <div class="text-xs text-muted-foreground">{{ pk.createdAt }}</div>
          </div>
          <Button
            variant="ghost"
            size="icon"
            class="size-7 text-muted-foreground hover:text-destructive"
            @click="removePasskey(pk.id)"
          >
            <icon-fa6-solid:trash class="size-3" />
          </Button>
        </div>
      </div>
    </CardSection>

    <!-- Sessions -->
    <CardSection :icon="IconDesktop" :title="$t('settings.sessions')">
      <EmptyState
        v-if="!sessions?.length"
        :icon="IconDesktop"
        :title="$t('settings.noSessions')"
        size="sm"
      />
      <div v-else class="space-y-2">
        <div
          v-for="session in sessions"
          :key="session.id"
          class="flex items-center justify-between rounded-xl border px-4 py-3"
        >
          <div class="min-w-0 flex-1">
            <div class="truncate text-sm font-medium">
              {{ session.userAgent || $t("settings.unknownDevice") }}
            </div>
            <div class="text-xs text-muted-foreground">{{ session.createdAt }}</div>
          </div>
          <Badge
            v-if="session.id === sessionData?.session?.id"
            variant="secondary"
            class="mr-2 text-xs"
            >{{ $t("settings.currentSession") }}</Badge
          >
          <Button
            v-if="session.id !== sessionData?.session?.id"
            variant="ghost"
            size="icon"
            class="size-7 shrink-0 text-muted-foreground hover:text-destructive"
            @click="removeSession(session)"
          >
            <icon-fa6-solid:trash class="size-3" />
          </Button>
        </div>
      </div>
    </CardSection>

    <!-- Notifications -->
    <CardSection :icon="IconBell" :title="$t('settings.notifications')">
      <!-- Global event x channel matrix -->
      <div class="mb-6">
        <h3 class="text-sm font-medium">{{ $t("settings.notificationMatrix") }}</h3>
        <p class="mb-3 text-sm text-muted-foreground">
          {{ $t("settings.notificationMatrixHint") }}
        </p>
        <NotificationMatrix />
      </div>

      <!-- Watched environments -->
      <h3 class="mb-3 text-sm font-medium">{{ $t("settings.watchedEnvironments") }}</h3>
      <EmptyState
        v-if="!subscribedShops?.length"
        :icon="IconBellSlash"
        :title="$t('settings.notSubscribed')"
        :description="$t('settings.notSubscribedHint')"
        size="sm"
      />
      <div v-else class="space-y-4">
        <div v-for="group in groupedSubscribedShops" :key="group.key" class="space-y-2">
          <h4 class="px-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {{ group.shopName ?? $t("settings.otherEnvironments") }}
          </h4>
          <div v-for="env in group.environments" :key="env.id" class="rounded-xl border">
            <div class="flex items-center justify-between px-4 py-3">
              <button
                type="button"
                class="flex min-w-0 flex-1 items-center gap-2 text-left"
                @click="toggleEnvExpanded(env.id)"
              >
                <icon-fa6-solid:chevron-right
                  class="size-3 shrink-0 text-muted-foreground transition-transform"
                  :class="{ 'rotate-90': expandedEnv === env.id }"
                />
                <span class="truncate text-sm font-medium">{{ env.name }}</span>
              </button>
              <Button
                variant="ghost"
                size="icon"
                class="size-7 text-muted-foreground hover:text-destructive"
                :title="$t('settings.unsubscribe')"
                @click="unsubscribeFromEnvironment(env.id)"
              >
                <icon-fa6-solid:bell-slash class="size-3" />
              </Button>
            </div>

            <div v-if="expandedEnv === env.id" class="space-y-3 border-t px-4 py-3">
              <p class="text-xs text-muted-foreground">{{ $t("settings.perEnvHint") }}</p>
              <NotificationMatrix :environment-id="env.id" />
            </div>
          </div>
        </div>
      </div>
    </CardSection>

    <!-- Delete Account -->
    <Card class="border-destructive/30">
      <CardHeader class="pb-3">
        <CardTitle class="flex items-center gap-2 text-base text-destructive">
          <icon-fa6-solid:triangle-exclamation class="size-4" />
          {{ $t("settings.deleteAccountTitle") }}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <Alert v-if="!canDeleteAccount" variant="destructive" class="mb-4">
          <AlertDescription>{{ $t("settings.deleteAccountOrgWarning") }}</AlertDescription>
        </Alert>
        <p class="mb-4 text-sm text-muted-foreground">{{ $t("settings.deleteAccountWarning") }}</p>
        <Button
          variant="destructive"
          :disabled="!canDeleteAccount"
          @click="showAccountDeletionModal = true"
        >
          <icon-fa6-solid:trash class="mr-1.5 size-3.5" />
          {{ $t("settings.deleteAccount") }}
        </Button>
      </CardContent>
    </Card>

    <!-- Modals -->
    <DeleteConfirmationModal
      :show="showAccountDeletionModal"
      :title="$t('settings.deleteAccount')"
      :entity-name="$t('settings.accountEntityName')"
      :require-password="true"
      @close="showAccountDeletionModal = false"
      @confirm="deleteUser"
      @password-change="(password) => (deleteCurrentPassword = password)"
    />

    <Dialog
      :open="showPasskeyCreationModal"
      @update:open="(v: boolean) => !v && (showPasskeyCreationModal = false)"
    >
      <DialogContent>
        <DialogHeader>
          <div class="flex items-start gap-3">
            <icon-fa6-solid:key class="mt-0.5 size-5 shrink-0 text-primary" />
            <DialogTitle>{{ $t("settings.addPasskeyTitle") }}</DialogTitle>
          </div>
        </DialogHeader>
        <template v-if="passkeyReauthRequired">
          <p class="text-muted-foreground" data-testid="passkey-reauth-required">
            {{ $t("settings.passkeyReauthRequired") }}
          </p>
          <DialogFooter>
            <Button variant="outline" @click="showPasskeyCreationModal = false">{{
              $t("common.cancel")
            }}</Button>
            <Button @click="signInAgainForPasskey">{{ $t("settings.signInAgain") }}</Button>
          </DialogFooter>
        </template>
        <template v-else>
          <p class="text-muted-foreground">{{ $t("settings.addPasskeyDesc") }}</p>
          <Input
            v-model="passKeyName"
            name="name"
            autocomplete="off"
            :placeholder="$t('settings.passkeyPlaceholder')"
          />
          <DialogFooter>
            <Button variant="outline" @click="showPasskeyCreationModal = false">{{
              $t("common.cancel")
            }}</Button>
            <Button @click="createPasskey">{{ $t("common.create") }}</Button>
          </DialogFooter>
        </template>
      </DialogContent>
    </Dialog>
  </div>
</template>

<script setup lang="ts">
import { requireMutation } from "@/helpers/apiError";
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import CardSection from "@/components/CardSection.vue";
import NotificationMatrix from "@/components/NotificationMatrix.vue";
import PasswordInput from "@/components/PasswordInput.vue";
import EmptyState from "@/components/EmptyState.vue";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import DeleteConfirmationModal from "@/components/modal/DeleteConfirmationModal.vue";

import IconUser from "~icons/fa6-solid/user";
import IconEnvelope from "~icons/fa6-solid/envelope";
import IconLock from "~icons/fa6-solid/lock";
import IconGithub from "~icons/fa6-brands/github";
import IconPasskey from "~icons/material-symbols/passkey";
import IconDesktop from "~icons/fa6-solid/desktop";
import IconBell from "~icons/fa6-solid/bell";
import IconBellSlash from "~icons/fa6-regular/bell-slash";
import { useRouter } from "vue-router";
import { setToken } from "@/helpers/api";
import { useAlert } from "@/composables/useAlert";
import { clearSession, useSession } from "@/composables/useSession";
import { useReturnUrl } from "@/composables/useReturnUrl";
import { resetAccountEnvironments } from "@/composables/useAccountEnvironments";
import { resetAccountShops } from "@/composables/useAccountShops";
import { useNotificationPreferences } from "@/composables/useNotificationPreferences";
import {
  changeEmail,
  changePassword,
  deletePasskey,
  deleteUser as apiDeleteUser,
  getAccountOrganizations,
  getAccountSubscribedEnvironments,
  linkSocial as apiLinkSocial,
  listAccounts,
  listSessions,
  listUserPasskeys,
  passkeyRegister,
  passkeyRegisterOptions,
  revokeSession,
  signOut,
  type SubscribedEnvironment,
  unlinkAccount,
  unsubscribeFromEnvironment as apiUnsubscribeFromEnvironment,
  updateUser,
} from "@/api/generated";
import { startRegistration } from "@simplewebauthn/browser";

const { t } = useI18n();
const { session: sessionData } = useSession();
const alert = useAlert();
const router = useRouter();
const { setReturnUrl } = useReturnUrl();

// The notification matrix UI lives in NotificationMatrix; here we only need to
// load the shared preference state once on mount.
const { loadAll: loadNotificationPreferences } = useNotificationPreferences();

const passKeyName = ref("");

interface PasskeyEntry {
  id: string;
  name: string | null;
  createdAt: string;
}
interface SessionEntry {
  id: string;
  expiresAt: string;
  createdAt: string;
  userAgent?: string | null;
  ipAddress?: string | null;
}

const passkeys = ref<PasskeyEntry[] | null>([]);
const sessions = ref<SessionEntry[] | null>([]);
const connectedProviders = ref<string[]>([]);
const subscribedShops = ref<SubscribedEnvironment[] | null>(null);
const expandedEnv = ref<number | null>(null);

// Watched environments grouped by the shop they belong to, so multiple
// environments of the same shop (e.g. Production, Staging) appear together.
const groupedSubscribedShops = computed(() => {
  const groups = new Map<
    string,
    { key: string; shopName: string | null; environments: SubscribedEnvironment[] }
  >();
  for (const env of subscribedShops.value ?? []) {
    const key = env.shopId != null ? `shop-${env.shopId}` : "no-shop";
    let group = groups.get(key);
    if (!group) {
      group = { key, shopName: env.shopName ?? null, environments: [] };
      groups.set(key, group);
    }
    group.environments.push(env);
  }
  return Array.from(groups.values());
});

const organizations = ref<{ id: string; name: string }[]>([]);
const deleteCurrentPassword = ref("");

const canDeleteAccount = computed(() => organizations.value.length === 0);

const profileName = ref(sessionData.value?.user?.name ?? "");

async function saveProfile() {
  if (profileName.value === sessionData.value?.user.name) return;
  if (profileName.value.length < 5) {
    alert.error(t("settings.nameMinLength"));
    return;
  }
  const { error } = await updateUser({ body: { name: profileName.value } });
  if (error) {
    alert.error((error as { message?: string }).message ?? t("settings.updateNameFailed"));
    return;
  }
  alert.success(t("settings.profileUpdated"));
}

const emailAddress = ref(sessionData.value?.user?.email ?? "");
const emailCurrentPassword = ref("");

async function saveEmail() {
  if (emailAddress.value === sessionData.value?.user.email) return;
  if (!emailCurrentPassword.value) {
    alert.error(t("settings.currentPasswordRequired"));
    return;
  }
  const { data, error } = await changeEmail({
    body: { newEmail: emailAddress.value, currentPassword: emailCurrentPassword.value },
  });
  if (error) {
    alert.error((error as { message?: string }).message ?? t("settings.changeEmailFailed"));
    return;
  }
  emailCurrentPassword.value = "";
  setToken(null);
  clearSession();
  await router.push({ name: "account.login" });
  if (data?.emailVerificationSent === false) {
    alert.error(t("settings.emailConfirmationFailed"));
  } else {
    alert.success(t("settings.emailUpdated"));
  }
}

const currentPassword = ref("");
const newPassword = ref("");
const confirmPassword = ref("");

async function savePassword() {
  if (!newPassword.value) return;
  if (!currentPassword.value) {
    alert.error(t("settings.currentPasswordRequired"));
    return;
  }
  if (newPassword.value.length < 8) {
    alert.error(t("settings.passwordMinLength"));
    return;
  }
  if (newPassword.value !== confirmPassword.value) {
    alert.error(t("settings.passwordsDoNotMatch"));
    return;
  }
  const { error } = await changePassword({
    body: { currentPassword: currentPassword.value, newPassword: newPassword.value },
  });
  if (error) {
    alert.error((error as { message?: string }).message ?? t("settings.changePasswordFailed"));
    return;
  }
  currentPassword.value = "";
  newPassword.value = "";
  confirmPassword.value = "";
  alert.success(t("settings.passwordChanged"));
}

async function loadPasskeys() {
  try {
    const { data } = await listUserPasskeys();
    if (data) passkeys.value = data;
  } catch {}
}
async function loadSessions() {
  try {
    const { data } = await listSessions();
    if (data) sessions.value = data;
  } catch {}
}
async function loadLinkedAccounts() {
  try {
    const { data } = await listAccounts();
    if (data && Array.isArray(data)) connectedProviders.value = data.map((a) => a.provider);
  } catch {}
}
async function loadOrganizations() {
  try {
    const { data } = await getAccountOrganizations();
    if (data) organizations.value = data;
  } catch {}
}
async function loadSubscribedEnvironments() {
  try {
    const { data } = await getAccountSubscribedEnvironments();
    subscribedShops.value = data ?? null;
  } catch (err) {
    alert.error(err instanceof Error ? err.message : String(err));
  }
}

function toggleEnvExpanded(environmentId: number) {
  expandedEnv.value = expandedEnv.value === environmentId ? null : environmentId;
}

const showAccountDeletionModal = ref(false);
const showPasskeyCreationModal = ref(false);
// Adding a passkey needs a recent sign-in; the API answers 403 otherwise.
const passkeyReauthRequired = ref(false);

function openPasskeyCreationModal() {
  passkeyReauthRequired.value = false;
  showPasskeyCreationModal.value = true;
}

async function signInAgainForPasskey() {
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
  // bring the user straight back here once they have signed in.
  setReturnUrl("/app/settings");
}

async function deleteUser() {
  if (deleteCurrentPassword.value === "") {
    alert.error(t("settings.passwordRequiredForDelete"));
    return;
  }
  try {
    const { error } = await apiDeleteUser();
    if (error) {
      alert.error(t("settings.errorDeleteAccount"));
      return;
    }
    alert.success(t("settings.accountDeleted"));
    setTimeout(() => {
      window.location.reload();
    }, 2000);
    showAccountDeletionModal.value = false;
  } catch {
    alert.error(t("settings.errorDeleteAccount"));
  }
}

async function createPasskey() {
  if (!passKeyName.value) {
    alert.error(t("settings.passkeyNameRequired"));
    return;
  }
  try {
    const {
      data: optionsData,
      error: optionsError,
      response: optionsResponse,
    } = await passkeyRegisterOptions();
    if (optionsResponse?.status === 403) {
      passkeyReauthRequired.value = true;
      return;
    }
    if (optionsError || !optionsData) {
      alert.error(t("settings.passkeyOptionsFailed"));
      return;
    }
    const { options, challengeKey } = optionsData as {
      options: { publicKey: Parameters<typeof startRegistration>[0]["optionsJSON"] };
      challengeKey: string;
    };
    const attestation = await startRegistration({ optionsJSON: options.publicKey });
    const { error: registerError, response: registerResponse } = await passkeyRegister({
      body: { challengeKey, name: passKeyName.value, ...attestation },
    });
    if (registerResponse?.status === 403) {
      passkeyReauthRequired.value = true;
      return;
    }
    if (registerError) {
      alert.error(t("settings.passkeyRegisterFailed"));
      return;
    }
    await loadPasskeys();
    showPasskeyCreationModal.value = false;
  } catch (err) {
    alert.error(err instanceof Error ? err.message : String(err));
  }
}

async function removePasskey(id: string) {
  try {
    requireMutation(
      await deletePasskey({ body: { id } }),
      "Failed to update account settings. Please try again.",
    );
    await loadPasskeys();
  } catch (err) {
    alert.error(err instanceof Error ? err.message : String(err));
  }
}
async function removeSession(session: SessionEntry) {
  try {
    requireMutation(
      await revokeSession({ body: { sessionId: session.id } }),
      "Failed to update account settings. Please try again.",
    );
    await loadSessions();
  } catch (err) {
    alert.error(err instanceof Error ? err.message : String(err));
  }
}

async function linkSocial(provider: "github") {
  try {
    const { data } = await apiLinkSocial({
      body: { provider, callbackURL: window.location.href },
    });
    if (data?.url) {
      const state = new URL(data.url).searchParams.get("state");
      if (state) sessionStorage.setItem("oauth_state", state);
      window.location.href = data.url;
    }
  } catch (err) {
    alert.error(err instanceof Error ? err.message : String(err));
  }
}

async function unlinkSocial(providerId: string) {
  try {
    const { error } = await unlinkAccount({ body: { providerId } });
    if (!error) {
      await loadLinkedAccounts();
      alert.success(t("settings.unlinkedProvider", { providerId }));
    } else {
      alert.error(t("settings.errorUnlinkAccount"));
    }
  } catch (err) {
    alert.error(err instanceof Error ? err.message : String(err));
  }
}

async function unsubscribeFromEnvironment(environmentId: number) {
  try {
    requireMutation(
      await apiUnsubscribeFromEnvironment({
        path: { environmentId },
      }),
      "Failed to update account settings. Please try again.",
    );
    await loadSubscribedEnvironments();
    alert.success(t("settings.unsubscribedEnvironment"));
  } catch (err) {
    alert.error(err instanceof Error ? err.message : String(err));
  }
}

onMounted(() => {
  loadPasskeys();
  loadSessions();
  loadLinkedAccounts();
  loadOrganizations();
  loadSubscribedEnvironments();
  loadNotificationPreferences();
});
</script>
