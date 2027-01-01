import type { Page } from "@playwright/test";
import { test, expect } from "@playwright/test";
import { FAKE_SHOP, PASSWORD, USERS } from "./support/constants";

// Signs in as the user without an organization, so no shared session.
test.use({ storageState: { cookies: [], origins: [] } });

const ORGANIZATION = "Onboarding E2E";

const setupCode = (clientSecret: string) =>
  btoa(JSON.stringify({ url: FAKE_SHOP.url, clientId: FAKE_SHOP.clientId, clientSecret }));

async function signIn(page: Page) {
  await page.goto("/account/login");
  await page.getByLabel("Email address").fill(USERS.regular.email);
  await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page.getByRole("button", { name: "User menu" })).toBeVisible();
}

// A retry or a second local run finds the organization of the run before. Its
// environments have to go first. Anything else in the account isn't ours: stop
// before deleting, because the test needs a user without an organization.
async function deletePreviousRun(page: Page) {
  const token = await page.evaluate(() => localStorage.getItem("shopmon_token"));
  const headers = { Authorization: `Bearer ${token}` };
  const list = async (path: string) => {
    const response = await page.request.get(`/api${path}`, { headers });
    expect(response.ok()).toBe(true);
    return (await response.json()) as { id: string | number; name: string }[];
  };
  const remove = async (path: string) => {
    const response = await page.request.delete(`/api${path}`, { headers });
    expect(response.ok()).toBe(true);
  };
  const organizations = await list("/account/organizations");
  expect(
    organizations.filter(({ name }) => name !== ORGANIZATION).map(({ name }) => name),
    `${USERS.regular.email} must not be in any other organization`,
  ).toEqual([]);
  for (const organization of organizations) {
    for (const environment of await list(`/organizations/${organization.id}/environments`)) {
      await remove(`/environments/${environment.id}`);
    }
    await remove(`/auth/organizations/${organization.id}`);
  }
}

test("guides a new user from no organization to a watched shop", async ({ page }) => {
  // Longer than the wait for the first check, which is a real job on the worker.
  test.setTimeout(90_000);
  await signIn(page);
  await deletePreviousRun(page);
  // Start over as somebody new: the browser still remembers the old session.
  await page.evaluate(() => localStorage.clear());
  await signIn(page);
  await page.goto("/app/dashboard");

  // 1. Organization: opens by itself, because nothing works without one.
  await expect(page.getByRole("heading", { name: "Create your organization" })).toBeVisible();
  await page.getByLabel("Organization name").fill(ORGANIZATION);
  await page.getByRole("button", { name: "Create organization" }).click();

  // 2. Shop: leaving is fine, the dashboard leads back.
  await expect(page.getByRole("heading", { name: "Connect your first shop" })).toBeVisible();
  await page.getByRole("link", { name: "Do this later" }).click();
  await page.getByRole("link", { name: "Start setup" }).click();

  const code = page.getByLabel("Paste the setup code here");
  const connect = page.getByRole("button", { name: "Connect shop" });
  await code.fill("not a setup code");
  await expect(page.getByText("This is not a complete setup code")).toBeVisible();
  await expect(connect).toBeDisabled();

  // The shop refuses these keys, and nothing is saved.
  await code.fill(setupCode("wrong"));
  await connect.click();
  await expect(page.getByText("The shop rejected the integration access keys")).toBeVisible();

  await code.fill(setupCode(FAKE_SHOP.clientSecret));
  await page.getByLabel("Shop name").fill("Onboarding Shop");
  await connect.click();

  // 3. First check: the worker reads the shop and reports what it found.
  await expect(
    page.getByRole("heading", { name: /^Your shop has \d+ things? to look at$/ }),
  ).toBeVisible({ timeout: 45_000 });
  await expect(page.getByText("6.7.8.0")).toBeVisible();

  // Leaving now keeps the setup on the dashboard until it is finished.
  await page.getByRole("link", { name: "Do this later" }).click();
  await expect(page.getByText("Onboarding Shop is connected.")).toBeVisible();
  await page.getByRole("link", { name: "Continue setup" }).click();

  // 4. Alerts
  await page.getByRole("button", { name: "Turn on alerts" }).click();
  await expect(page.getByText(`You get them by email at ${USERS.regular.email}`)).toBeVisible();
  await page.getByRole("button", { name: "Open my shop" }).click();
  await expect(page).toHaveURL(/\/app\/environments\/\d+$/);
  await page
    .getByRole("navigation", { name: "Environment sections" })
    .getByRole("link", { name: /^Checks/ })
    .click();
  await expect(page.getByText("The admin worker is enabled")).toBeVisible();

  // Alerts were really saved, and the dashboard no longer asks.
  await page.goto("/app/settings");
  await expect(page.getByText("Onboarding Shop").first()).toBeVisible();
  await page.goto("/app/dashboard");
  await expect(page.getByRole("link", { name: /Onboarding Shop/ }).first()).toBeVisible();
  await expect(page.getByRole("link", { name: "Continue setup" })).toBeHidden();
});
