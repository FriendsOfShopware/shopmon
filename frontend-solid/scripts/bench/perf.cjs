// Time from navigation start to the last shop card appearing on /app/shops,
// with 1,000 shops and 4x CPU throttling. Same mocked API for both builds.
const { chromium } = require("playwright");
const [base, runs] = [process.argv[2], Number(process.argv[3] || 5)];
const N = Number(process.env.N || 1000);
const envs = Array.from({ length: N }, (_, i) => ({ id: i + 1, shopId: i + 1, name: "prod", status: ["green", "yellow", "red"][i % 3], favicon: null, shopwareVersion: "6.7.2.0", url: "https://x", organizationId: "o1", organizationName: "Org", shopName: "S", lastScrapedAt: null, lastScrapedError: null }));
const shops = Array.from({ length: N }, (_, i) => ({ id: i + 1, name: `Shop ${i + 1}`, description: i % 2 ? "desc" : null, defaultEnvironmentId: i + 1, gitUrl: null, organizationId: "o1", organizationName: "Org" }));
const session = { user: { id: "u1", name: "T", email: "t@example.com", role: "user", image: null, emailVerified: true }, session: { id: "s1", userId: "u1", expiresAt: "2030-01-01", activeOrganizationId: "o1" } };
(async () => {
  const browser = await chromium.launch();
  const times = [], heaps = [];
  for (let r = 0; r < runs; r++) {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
    await ctx.addInitScript(() => localStorage.setItem("shopmon_token", "tok"));
    await ctx.route("**/api/**", (route) => {
      const p = new URL(route.request().url()).pathname.replace(/^\/api/, "");
      const body = { "/info/config": {}, "/auth/session": session, "/account/shops": shops, "/account/environments": envs, "/notifications": [], "/account/organizations": [{ id: "o1", name: "Org" }], "/account/me": { locale: "en" } }[p];
      return route.fulfill({ status: body ? 200 : 404, contentType: "application/json", body: JSON.stringify(body ?? {}) });
    });
    await ctx.route(/dicebear/, (r) => r.fulfill({ status: 200, contentType: "image/svg+xml", body: "<svg xmlns='http://www.w3.org/2000/svg'/>" }));
    const page = await ctx.newPage();
    const cdp = await ctx.newCDPSession(page);
    await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });
    await page.goto(base + "/app/shops", { waitUntil: "commit" });
    await page.waitForSelector(`text=Shop ${N}`, { timeout: 60000 }).catch(async (e) => { await page.screenshot({ path: "/tmp/shots/perf-fail.png" }); console.log("url", page.url()); throw e; });
    times.push(await page.evaluate(() => performance.now()));
    await cdp.send("HeapProfiler.collectGarbage");
    heaps.push((await cdp.send("Runtime.getHeapUsage")).usedSize / 1048576);
    await ctx.close();
  }
  const med = (a) => [...a].sort((x, y) => x - y)[Math.floor(a.length / 2)];
  console.log(`median ${med(times).toFixed(0)} ms (runs: ${times.map((t) => t.toFixed(0)).join(", ")}), heap ${med(heaps).toFixed(1)} MB`);
  await browser.close();
})();
