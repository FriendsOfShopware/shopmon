// Drives the built app with a mocked API: login page (hydration + validation),
// sign-in, then the /app/shops shell (sidebar, shop list, dropdown, popover).
const { chromium } = require("playwright");
const base = process.argv[2];
const out = process.argv[3];
const session = { user: { id: "u1", name: "Soner Test", email: "test@example.com", role: "user", image: null, emailVerified: true }, session: { id: "s1", userId: "u1", expiresAt: "2030-01-01", activeOrganizationId: "o1" } };
const envs = [
  { id: 1, shopId: 10, name: "prod", status: "green", favicon: null, shopwareVersion: "6.7.2.0", url: "https://a", organizationId: "o1", organizationName: "Org", shopName: "Demo", lastScrapedAt: null, lastScrapedError: null },
  { id: 2, shopId: 10, name: "stage", status: "yellow", favicon: null, shopwareVersion: "6.7.3.0", url: "https://b", organizationId: "o1", organizationName: "Org", shopName: "Demo", lastScrapedAt: null, lastScrapedError: null },
  { id: 3, shopId: 11, name: "prod", status: "red", favicon: null, shopwareVersion: "6.6.10.4", url: "https://c", organizationId: "o1", organizationName: "Org", shopName: "Outlet", lastScrapedAt: null, lastScrapedError: null },
];
const shops = [
  { id: 10, name: "Demo Store", description: "Main B2C shop", defaultEnvironmentId: 1, gitUrl: null, organizationId: "o1", organizationName: "Org" },
  { id: 11, name: "Outlet", description: null, defaultEnvironmentId: 3, gitUrl: null, organizationId: "o1", organizationName: "Org" },
];
const notifications = [{ id: 5, createdAt: "2026-12-30T10:00:00Z", key: "k", level: "error", link: { url: "/app/shops", label: "" }, message: "Shop Outlet is down", title: "Status changed", read: false, userId: "u1" }];
(async () => {
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
  const errors = [];
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  page.on("pageerror", (e) => errors.push(String(e)));
  let loggedIn = false;
  await page.route("**/api/**", async (route) => {
    const p = new URL(route.request().url()).pathname.replace(/^\/api/, "");
    const json = (b, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(b) });
    if (p === "/info/config") return json({ registrationEnabled: true, githubAuthEnabled: true });
    if (p === "/auth/sign-in/email") { loggedIn = true; return json({ token: "tok" }); }
    if (p === "/auth/session") return loggedIn ? json(session) : json({ message: "no" }, 401);
    if (p === "/account/shops") return json(shops);
    if (p === "/account/environments") return json(envs);
    if (p === "/notifications") return json(notifications);
    if (p === "/notifications/mark-read") return json({});
    if (p === "/account/organizations") return json([{ id: "o1", name: "FriendsOfShopware" }, { id: "o2", name: "Other Org" }]);
    if (p === "/account/me") return json({ locale: "en" });
    return json({ message: "unmocked " + p }, 404);
  });
  const t0 = Date.now();
  await page.goto(base + "/account/login");
  const prerendered = await page.evaluate(() => document.querySelector("h1")?.textContent);
  console.log("login h1:", prerendered);
  await page.waitForLoadState("networkidle");
  // hydration check: empty submit shows zod messages, dark toggle flips class
  await page.click("button[type=submit]");
  await page.waitForTimeout(200);
  console.log("validation:", await page.$$eval("p.text-destructive", (els) => els.map((e) => e.textContent)));
  await page.click("button[aria-label='Toggle theme']");
  console.log("dark after toggle:", await page.evaluate(() => document.documentElement.classList.contains("dark")));
  await page.click("button[aria-label='Toggle theme']");
  await page.screenshot({ path: out + "/login.png" });
  await page.fill("#login-email", "test@example.com");
  await page.fill("#login-password", "secret");
  await page.click("button[type=submit]");
  await page.waitForURL("**/app/dashboard");
  console.log("after login:", new URL(page.url()).pathname);
  await page.click("a[href='/app/shops']");
  await page.waitForSelector("text=Demo Store");
  console.log("shop cards:", await page.$$eval("main .grid > a", (els) => els.map((e) => e.innerText.replace(/\s+/g, " ").trim())));
  console.log("sidebar active:", await page.$$eval("[data-active=true]", (els) => els.map((e) => e.textContent.trim())));
  await page.screenshot({ path: out + "/shops.png" });
  await page.click("button[aria-label='View notifications']");
  await page.waitForTimeout(300);
  console.log("popover:", await page.$eval("[data-popper-positioner], [role=dialog]", (e) => e.innerText.slice(0, 120)).catch(() => "none"));
  await page.screenshot({ path: out + "/notifications.png" });
  await page.keyboard.press("Escape");
  await page.click("button[aria-label='User menu']");
  await page.waitForTimeout(300);
  console.log("menu items:", await page.$$eval("[role=menuitem]", (els) => els.map((e) => e.textContent.trim())));
  await page.screenshot({ path: out + "/user-menu.png" });
  await page.keyboard.press("Escape");
  await page.click("button[data-sidebar=trigger]");
  await page.waitForTimeout(300);
  console.log("sidebar state:", await page.$eval("[data-slot=sidebar]", (e) => e.dataset.state));
  await page.screenshot({ path: out + "/collapsed.png" });
  console.log("errors:", errors);
  await browser.close();
})();
