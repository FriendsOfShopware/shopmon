// Port of views/auth/Login.vue. Same API calls and flow; vee-validate is
// replaced by lib/form.ts and RouterLink by plain anchors.
import { startAuthentication } from "@simplewebauthn/browser";
import { useNavigate, useSearchParams } from "@solidjs/router";
import { createSignal, Show } from "solid-js";
import { z } from "zod";

import {
  passkeyLogin,
  passkeyLoginOptions,
  sendVerificationEmail,
  signInEmail,
  signInSocial,
  signInSso,
} from "@/api/generated";
import { takePendingInvitation } from "@/composables/usePendingInvitation";
import { setToken } from "@/helpers/api";
import { PasswordInput } from "~/components/common";
import { Button } from "~/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label,
  Separator,
} from "~/components/ui/primitives";
import { t } from "~/i18n";
import { createForm } from "~/lib/form";
import { alerts, fetchSession, instanceConfig, returnUrl, setReturnUrl } from "~/state";

import IconArrowRight from "~icons/fa6-solid/arrow-right";
import IconLoading from "~icons/line-md/loading-twotone-loop";
import IconPasskey from "~icons/material-symbols/passkey";
import IconGithub from "~icons/mdi/github";

export default function Login() {
  const navigate = useNavigate();
  const [query] = useSearchParams();
  const invitationId = () => (typeof query.invitation === "string" ? query.invitation : undefined);

  const [passkeyBusy, setPasskeyBusy] = createSignal(false);
  const [githubBusy, setGithubBusy] = createSignal(false);
  const [ssoBusy, setSsoBusy] = createSignal(false);
  const [confirmBusy, setConfirmBusy] = createSignal(false);
  const [ssoEmail, setSsoEmail] = createSignal("");

  const form = createForm(
    () =>
      z.object({
        email: z.string().min(1, t("validation.emailRequired")).email(),
        password: z.string().min(1, t("validation.passwordRequired")),
      }),
    { email: "", password: "" },
  );

  async function goToDashboard() {
    await fetchSession();
    const pending = takePendingInvitation();
    const target = pending
      ? `/app/organizations/accept/${encodeURIComponent(pending)}`
      : (returnUrl() ?? "/app/dashboard");
    setReturnUrl(null);
    navigate(target);
  }

  const onSubmit = form.handleSubmit(async (values) => {
    const { data, error } = await signInEmail({ body: values });
    if (error) {
      alerts.error((error as { message?: string }).message ?? t("auth.failedSignIn"));
      return;
    }
    if (data?.token) setToken(data.token);
    await goToDashboard();
  });

  async function resendConfirmation() {
    const email = z.string().email().safeParse(form.values().email);
    if (!email.success) return alerts.error(t("validation.emailRequired"));
    setConfirmBusy(true);
    try {
      const { error } = await sendVerificationEmail({ body: { email: email.data } });
      if (error) {
        alerts.error((error as { message?: string }).message ?? t("auth.failedVerifyEmail"));
        return;
      }
      alerts.success(t("auth.confirmationEmailSent"));
    } finally {
      setConfirmBusy(false);
    }
  }

  async function webauthnLogin() {
    setPasskeyBusy(true);
    try {
      const { data: optionsData, error: optionsError } = await passkeyLoginOptions();
      if (optionsError || !optionsData) {
        alerts.error(t("auth.failedSignInPasskey"));
        setPasskeyBusy(false);
        return;
      }
      const { options, challengeKey } = optionsData as {
        options: { publicKey: Parameters<typeof startAuthentication>[0]["optionsJSON"] };
        challengeKey: string;
      };
      const assertion = await startAuthentication({ optionsJSON: options.publicKey });
      const { data: loginData, error } = await passkeyLogin({ body: { challengeKey, ...assertion } });
      if (error) {
        alerts.error(t("auth.passkeyNeedsVerification"));
        setPasskeyBusy(false);
        return;
      }
      const token = (loginData as { token?: string })?.token;
      if (token) setToken(token);
      await goToDashboard();
    } catch (e: unknown) {
      alerts.error(
        e instanceof Error && e.name === "NotAllowedError"
          ? t("auth.passkeyNeedsVerification")
          : e instanceof Error
            ? e.message
            : String(e),
      );
      setPasskeyBusy(false);
    }
  }

  function redirectTo(url: string) {
    const state = new URL(url).searchParams.get("state");
    if (state) sessionStorage.setItem("oauth_state", state);
    window.location.href = url;
  }

  async function githubLogin() {
    setGithubBusy(true);
    try {
      const { data, error } = await signInSocial({
        body: { provider: "github", callbackURL: `${window.location.origin}${returnUrl() ?? "/"}` },
      });
      if (error || !data?.url) {
        alerts.error(t("auth.failedSignInGithub"));
        setGithubBusy(false);
        return;
      }
      redirectTo(data.url);
    } catch (e: unknown) {
      alerts.error(e instanceof Error ? e.message : t("auth.failedSignInGithub"));
      setGithubBusy(false);
    }
  }

  async function ssoLogin() {
    if (!ssoEmail()) return alerts.error(t("auth.pleaseEnterWorkEmail"));
    setSsoBusy(true);
    try {
      const { data, error } = await signInSso({
        body: { email: ssoEmail(), callbackURL: `${window.location.origin}${returnUrl() ?? "/"}` },
      });
      if (error || !data?.url) {
        const err = error as unknown as { status?: number; message?: string } | undefined;
        alerts.error(err?.status === 404 ? t("auth.noSSOProvider") : (err?.message ?? t("auth.ssoLoginFailed")));
      } else {
        redirectTo(data.url);
      }
    } catch (e: unknown) {
      alerts.error(e instanceof Error ? e.message : t("auth.ssoLoginFailed"));
    } finally {
      setSsoBusy(false);
    }
  }

  const registerHref = () =>
    invitationId() ? `/account/register?invitation=${encodeURIComponent(invitationId()!)}` : "/account/register";

  return (
    <Card class="border-0 shadow-none sm:border sm:shadow-sm">
      <CardHeader class="space-y-1 px-6 pt-6 pb-2 text-center">
        <CardTitle as="h1" class="text-2xl font-semibold tracking-tight">
          {t("auth.signIn")}
        </CardTitle>
        <Show when={invitationId()}>
          <CardDescription data-testid="invitation-hint">{t("auth.invitationLoginHint")}</CardDescription>
        </Show>
        <Show when={invitationId() || instanceConfig()?.registrationEnabled !== false}>
          <CardDescription>
            {t("auth.newToShopmon")}{" "}
            <a href={registerHref()} class="font-medium text-primary underline-offset-4 hover:underline">
              {t("auth.createAccount")}
            </a>
          </CardDescription>
        </Show>
      </CardHeader>

      <CardContent class="px-6 pb-6">
        <div class="flex flex-col gap-3">
          <Show when={instanceConfig()?.githubAuthEnabled !== false}>
            <Button variant="outline" class="w-full" disabled={githubBusy()} onClick={githubLogin}>
              {githubBusy() ? <IconLoading class="size-5" /> : <IconGithub class="size-5" aria-hidden="true" />}
              {t("auth.continueGithub")}
            </Button>
          </Show>
          <Button variant="outline" class="w-full" disabled={passkeyBusy()} onClick={webauthnLogin}>
            {passkeyBusy() ? <IconLoading class="size-5" /> : <IconPasskey class="size-5" aria-hidden="true" />}
            {t("auth.loginPasskey")}
          </Button>
        </div>

        <div class="relative my-6">
          <Separator />
          <span class="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 bg-card px-3 text-xs text-muted-foreground">
            {t("common.or")}
          </span>
        </div>

        <form class="flex flex-col gap-4" onSubmit={onSubmit} novalidate>
          <div data-slot="form-item" class="grid gap-2">
            <Label for="login-email" class={form.errors().email ? "text-destructive" : undefined}>
              {t("common.emailAddress")}
            </Label>
            <Input id="login-email" type="email" autocomplete="email" {...form.field("email")} />
            <Show when={form.errors().email}>
              <p class="text-destructive text-sm">{form.errors().email}</p>
            </Show>
          </div>

          <div data-slot="form-item" class="grid gap-2">
            <div class="flex items-center justify-between">
              <Label for="login-password" class={form.errors().password ? "text-destructive" : undefined}>
                {t("common.password")}
              </Label>
              <a
                href="/account/forgot-password"
                class="text-xs text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
              >
                {t("auth.forgotPassword")}
              </a>
            </div>
            <PasswordInput id="login-password" autocomplete="current-password" {...form.field("password")} />
            <Show when={form.errors().password}>
              <p class="text-destructive text-sm">{form.errors().password}</p>
            </Show>
          </div>

          <Button type="submit" class="mt-2 w-full" disabled={form.submitting()}>
            <Show when={form.submitting()}>
              <IconLoading class="size-5" />
            </Show>
            {t("auth.signInButton")}
          </Button>
          <Button variant="link" disabled={confirmBusy()} onClick={resendConfirmation}>
            {t("auth.resendConfirmation")}
          </Button>
        </form>

        <div class="mt-6 rounded-lg border border-dashed p-4">
          <p class="mb-3 text-center text-sm font-medium text-muted-foreground">{t("auth.enterpriseSSO")}</p>
          <div class="flex gap-2">
            <Input
              type="email"
              class="flex-1"
              placeholder={t("auth.enterWorkEmail")}
              value={ssoEmail()}
              onInput={(e: InputEvent & { currentTarget: HTMLInputElement }) => setSsoEmail(e.currentTarget.value)}
              onKeyUp={(e: KeyboardEvent) => e.key === "Enter" && ssoLogin()}
            />
            <Button
              size="icon"
              aria-label={t("auth.ssoLogin")}
              disabled={ssoBusy() || !ssoEmail()}
              onClick={ssoLogin}
            >
              {ssoBusy() ? <IconLoading class="size-4" /> : <IconArrowRight class="size-4" aria-hidden="true" />}
            </Button>
          </div>
          <p class="mt-2 text-center text-xs text-muted-foreground">{t("auth.ssoHelp")}</p>
        </div>
      </CardContent>
    </Card>
  );
}
