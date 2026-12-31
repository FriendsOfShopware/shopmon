const { chromium } = require("playwright");
(async () => {
  const b = await chromium.launch(); const p = await b.newPage();
  await p.route("**/api/**", (r) => r.fulfill({ status: 401, contentType: "application/json", body: "{}" }));
  await p.goto(process.argv[2] + "/app/shops"); await p.waitForURL("**/account/login", { timeout: 10000 });
  console.log("unauthenticated /app/shops ->", new URL(p.url()).pathname);
  await p.click("text=DE"); await p.waitForTimeout(200);
  console.log("after locale toggle h1:", await p.textContent("h1"));
  await b.close();
})();
