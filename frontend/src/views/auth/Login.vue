<template>
  <Card class="border-0 shadow-none sm:border sm:shadow-sm">
    <CardHeader class="space-y-1 px-6 pt-6 pb-2 text-center">
      <CardTitle as="h1" class="text-2xl font-semibold tracking-tight">
        {{ $t("auth.signIn") }}
      </CardTitle>
      <CardDescription v-if="invitationId" data-testid="invitation-hint">
        {{ $t("auth.invitationLoginHint") }}
      </CardDescription>
      <CardDescription v-if="invitationId || instanceConfig?.registrationEnabled !== false">
        {{ $t("auth.newToShopmon") }}
        {{ " " }}
        <RouterLink
          :to="{
            name: 'account.register',
            query: invitationId ? { invitation: invitationId } : undefined,
          }"
          class="font-medium text-primary underline-offset-4 hover:underline"
        >
          {{ $t("auth.createAccount") }}
        </RouterLink>
      </CardDescription>
    </CardHeader>

    <CardContent class="px-6 pb-6">
      <!-- Social & Passkey login buttons -->
      <div class="flex flex-col gap-3">
        <Button
          v-if="instanceConfig?.githubAuthEnabled !== false"
          type="button"
          variant="outline"
          class="w-full"
          :disabled="isGithubLoading"
          @click="githubLogin"
        >
          <icon-mdi:github v-if="!isGithubLoading" class="size-5" aria-hidden="true" />
          <icon-line-md:loading-twotone-loop v-else class="size-5" />
          {{ $t("auth.continueGithub") }}
        </Button>

        <Button
          type="button"
          variant="outline"
          class="w-full"
          :disabled="isAuthenticated"
          @click="webauthnLogin"
        >
          <icon-material-symbols:passkey
            v-if="!isAuthenticated"
            class="size-5"
            aria-hidden="true"
          />
          <icon-line-md:loading-twotone-loop v-else class="size-5" />
          {{ $t("auth.loginPasskey") }}
        </Button>
      </div>

      <!-- Divider -->
      <div class="relative my-6">
        <Separator />
        <span
          class="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 bg-card px-3 text-xs text-muted-foreground"
        >
          {{ $t("common.or") }}
        </span>
      </div>

      <!-- Email / Password form -->
      <form class="flex flex-col gap-4" @submit="onSubmit">
        <FormField v-slot="{ componentField }" name="email">
          <FormItem>
            <FormLabel>{{ $t("common.emailAddress") }}</FormLabel>
            <FormControl>
              <Input type="email" autocomplete="email" v-bind="componentField" />
            </FormControl>
            <FormMessage />
          </FormItem>
        </FormField>

        <FormField v-slot="{ componentField }" name="password">
          <FormItem>
            <div class="flex items-center justify-between">
              <FormLabel>{{ $t("common.password") }}</FormLabel>
              <RouterLink
                :to="{ name: 'account.forgot.password' }"
                class="text-xs text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
              >
                {{ $t("auth.forgotPassword") }}
              </RouterLink>
            </div>
            <FormControl>
              <PasswordInput v-bind="componentField" />
            </FormControl>
            <FormMessage />
          </FormItem>
        </FormField>

        <Button type="submit" class="mt-2 w-full" :disabled="isSubmitting">
          <icon-line-md:loading-twotone-loop v-if="isSubmitting" class="size-5" />
          {{ $t("auth.signInButton") }}
        </Button>
        <Button
          type="button"
          variant="link"
          :disabled="isSendingConfirmation"
          @click="resendConfirmation"
        >
          {{ $t("auth.resendConfirmation") }}
        </Button>
      </form>

      <!-- Enterprise SSO -->
      <div class="mt-6 rounded-lg border border-dashed p-4">
        <p class="mb-3 text-center text-sm font-medium text-muted-foreground">
          {{ $t("auth.enterpriseSSO") }}
        </p>
        <div class="flex gap-2">
          <Input
            v-model="ssoEmail"
            type="email"
            class="flex-1"
            :placeholder="$t('auth.enterWorkEmail')"
            @keyup.enter="ssoLogin"
          />
          <Button
            type="button"
            size="icon"
            :aria-label="$t('auth.ssoLogin')"
            :disabled="isSSOLoading || !ssoEmail"
            @click="ssoLogin"
          >
            <icon-fa6-solid:arrow-right v-if="!isSSOLoading" class="size-4" aria-hidden="true" />
            <icon-line-md:loading-twotone-loop v-else class="size-4" />
          </Button>
        </div>
        <p class="mt-2 text-center text-xs text-muted-foreground">{{ $t("auth.ssoHelp") }}</p>
      </div>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
import { ref } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";
import * as z from "zod/mini";
import { useForm } from "vee-validate";
import { toTypedSchema } from "@/helpers/toTypedSchema";
import type { startAuthentication } from "@simplewebauthn/browser";

import { useAlert } from "@/composables/useAlert";
import { useInstanceConfig } from "@/composables/useInstanceConfig";
import { useReturnUrl } from "@/composables/useReturnUrl";
import { takePendingInvitation } from "@/composables/usePendingInvitation";
import { fetchSession } from "@/composables/useSession";
import { setToken } from "@/helpers/api";
import {
  passkeyLogin,
  passkeyLoginOptions,
  signInEmail,
  signInSocial,
  signInSso,
  sendVerificationEmail,
} from "@/api/generated";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { FormField, FormItem, FormControl, FormLabel, FormMessage } from "@/components/ui/form";
import PasswordInput from "@/components/PasswordInput.vue";

const { t } = useI18n();
const router = useRouter();
const route = useRoute();
const invitationId =
  typeof route.query.invitation === "string" ? route.query.invitation : undefined;
const { returnUrl, clearReturnUrl } = useReturnUrl();
const { config: instanceConfig } = useInstanceConfig();

const isAuthenticated = ref(false);
const isGithubLoading = ref(false);
const isSSOLoading = ref(false);
const ssoEmail = ref("");
const alert = useAlert();

const schema = z.object({
  email: z
    .string({ error: t("validation.emailRequired") })
    .check(z.minLength(1, t("validation.emailRequired")), z.email(t("validation.emailInvalid"))),
  password: z
    .string({ error: t("validation.passwordRequired") })
    .check(z.minLength(1, t("validation.passwordRequired"))),
});

const { handleSubmit, isSubmitting, values } = useForm({
  validationSchema: toTypedSchema(schema),
});

async function goToDashboard() {
  await fetchSession();
  // A remembered invitation wins over the return URL: the router sets that to
  // the dashboard whenever the login page opens, e.g. after confirming email.
  const pendingInvitation = takePendingInvitation();
  const redirectUrl = pendingInvitation
    ? `/app/organizations/accept/${encodeURIComponent(pendingInvitation)}`
    : (returnUrl.value ?? "/app/dashboard");
  clearReturnUrl();
  await router.push(redirectUrl);
}

const isSendingConfirmation = ref(false);

async function resendConfirmation() {
  const email = z.email().safeParse(values.email);
  if (!email.success) {
    alert.error(t("validation.emailRequired"));
    return;
  }
  isSendingConfirmation.value = true;
  try {
    const { error } = await sendVerificationEmail({ body: { email: email.data } });
    if (error) {
      alert.error((error as { message?: string }).message ?? t("auth.failedVerifyEmail"));
      return;
    }
    alert.success(t("auth.confirmationEmailSent"));
  } finally {
    isSendingConfirmation.value = false;
  }
}

const onSubmit = handleSubmit(async (values) => {
  const { data, error } = await signInEmail({
    body: { email: values.email, password: values.password },
  });

  if (error) {
    alert.error((error as { message?: string }).message ?? t("auth.failedSignIn"));
    return;
  }

  if (data?.token) {
    setToken(data.token);
  }

  await goToDashboard();
});

async function webauthnLogin() {
  isAuthenticated.value = true;

  try {
    // Get login options from server
    // Loads the passkey library while the options are fetched.
    const webauthn = import("@simplewebauthn/browser");
    const { data: optionsData, error: optionsError } = await passkeyLoginOptions();

    if (optionsError || !optionsData) {
      alert.error(t("auth.failedSignInPasskey"));
      isAuthenticated.value = false;
      return;
    }

    const { options, challengeKey } = optionsData as {
      options: { publicKey: Parameters<typeof startAuthentication>[0]["optionsJSON"] };
      challengeKey: string;
    };

    // Run WebAuthn browser API
    const { startAuthentication: start } = await webauthn;
    const assertion = await start({ optionsJSON: options.publicKey });

    // Send assertion to server
    const { data: loginData, error } = await passkeyLogin({
      body: { challengeKey, ...assertion },
    });

    if (error) {
      // The server refuses a passkey that was used without a PIN or biometric.
      alert.error(t("auth.passkeyNeedsVerification"));
      isAuthenticated.value = false;
      return;
    }

    const passkeyToken = (loginData as { token?: string })?.token;
    if (passkeyToken) {
      setToken(passkeyToken);
    }

    await goToDashboard();
  } catch (e: unknown) {
    // Browsers report a cancelled prompt, and a security key that has no PIN
    // for the required user verification, both as NotAllowedError.
    if (e instanceof Error && e.name === "NotAllowedError") {
      alert.error(t("auth.passkeyNeedsVerification"));
    } else {
      alert.error(e instanceof Error ? e.message : String(e));
    }
    isAuthenticated.value = false;
  }
}

async function githubLogin() {
  isGithubLoading.value = true;

  try {
    const redirectUrl = returnUrl.value ?? "/";
    const { data, error } = await signInSocial({
      body: { provider: "github", callbackURL: `${window.location.origin}${redirectUrl}` },
    });

    if (error || !data?.url) {
      alert.error(t("auth.failedSignInGithub"));
      isGithubLoading.value = false;
      return;
    }

    // Store state for client-side verification on callback
    const oauthUrl = new URL(data.url);
    const state = oauthUrl.searchParams.get("state");
    if (state) {
      sessionStorage.setItem("oauth_state", state);
    }

    // Redirect to the OAuth provider
    window.location.href = data.url;
  } catch (e: unknown) {
    alert.error(e instanceof Error ? e.message : t("auth.failedSignInGithub"));
    isGithubLoading.value = false;
  }
}

async function ssoLogin() {
  if (!ssoEmail.value) {
    alert.error(t("auth.pleaseEnterWorkEmail"));
    return;
  }

  isSSOLoading.value = true;

  try {
    const redirectUrl = returnUrl.value ?? "/";
    const { data, error } = await signInSso({
      body: {
        email: ssoEmail.value,
        callbackURL: `${window.location.origin}${redirectUrl}`,
      },
    });

    if (error || !data?.url) {
      if (error && (error as unknown as { status?: number }).status === 404) {
        alert.error(t("auth.noSSOProvider"));
      } else {
        alert.error(
          (error as unknown as { message?: string })?.message ?? t("auth.ssoLoginFailed"),
        );
      }
    } else {
      // Store state for client-side verification on callback
      const oauthUrl = new URL(data.url);
      const state = oauthUrl.searchParams.get("state");
      if (state) {
        sessionStorage.setItem("oauth_state", state);
      }

      window.location.href = data.url;
    }
  } catch (e: unknown) {
    alert.error(e instanceof Error ? e.message : t("auth.ssoLoginFailed"));
  } finally {
    isSSOLoading.value = false;
  }
}
</script>
