import type { CDPSession, Page } from "@playwright/test";
import { test, expect } from "@playwright/test";
import { PASSWORD, USERS } from "./support/constants";

// Passkey flows sign in themselves, so they run without the shared session.
test.use({ storageState: { cookies: [], origins: [] } });

type VirtualAuthenticator = { client: CDPSession; authenticatorId: string };

// Chrome's virtual authenticator acts as a security key. `hasUserVerification`
// false models a key that has no PIN set.
async function addAuthenticator(
  page: Page,
  hasUserVerification: boolean,
): Promise<VirtualAuthenticator> {
  const client = await page.context().newCDPSession(page);
  await client.send("WebAuthn.enable");
  const { authenticatorId } = await client.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "usb",
      hasResidentKey: true,
      hasUserVerification,
      isUserVerified: hasUserVerification,
      automaticPresenceSimulation: true,
    },
  });
  return { client, authenticatorId };
}

async function signInWithPassword(page: Page) {
  await page.goto("/account/login");
  await page.getByLabel("Email address").fill(USERS.member.email);
  await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page.getByRole("button", { name: "User menu" })).toBeVisible();
}

async function registerPasskey(page: Page, name: string) {
  await page.goto("/app/settings");
  await page.getByRole("button", { name: "Add a new Device" }).click();
  await page.getByPlaceholder("e.g. MacBook Pro").fill(name);
  await page.getByRole("button", { name: "Create" }).click();
  await expect(page.getByText(name)).toBeVisible();
}

async function signOut(page: Page) {
  await page.getByRole("button", { name: "User menu" }).click();
  await page.getByRole("menuitem", { name: "Logout" }).click();
  await expect(page.getByRole("button", { name: "User menu" })).toBeHidden();
}

test.describe("passkeys", () => {
  test.describe.configure({ mode: "serial" });

  test("signs in with a passkey that verifies the user", async ({ page }) => {
    await addAuthenticator(page, true);
    await signInWithPassword(page);
    await registerPasskey(page, `E2E key ${Date.now()}`);
    await signOut(page);

    await page.goto("/account/login");
    await page.getByRole("button", { name: "Login using Passkey" }).click();
    await expect(page).toHaveURL(/\/app\/dashboard/);
  });

  test("explains a missing PIN when a security key cannot verify the user", async ({ page }) => {
    const verifying = await addAuthenticator(page, true);
    await signInWithPassword(page);
    await registerPasskey(page, `E2E key ${Date.now()}`);
    await signOut(page);

    // Move the passkey to a key without a PIN.
    const { credentials } = await verifying.client.send("WebAuthn.getCredentials", {
      authenticatorId: verifying.authenticatorId,
    });
    await verifying.client.send("WebAuthn.removeVirtualAuthenticator", {
      authenticatorId: verifying.authenticatorId,
    });
    const noPin = await addAuthenticator(page, false);
    for (const credential of credentials) {
      await noPin.client.send("WebAuthn.addCredential", {
        authenticatorId: noPin.authenticatorId,
        credential,
      });
    }

    await page.goto("/account/login");
    await page.getByRole("button", { name: "Login using Passkey" }).click();
    await expect(
      page.getByText("If you use a security key, make sure it has a PIN set up"),
    ).toBeVisible();
    await expect(page).toHaveURL(/\/account\/login/);
  });
});
