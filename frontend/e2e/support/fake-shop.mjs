// The smallest Shopware admin API that Shopmon can connect to and check.
// Playwright starts it (see `webServer` in playwright.config.ts), so the
// onboarding test needs no real shop. Anything it does not know answers 404,
// as a shop without FroshTools does.
import { createServer } from "node:http";

const PORT = Number(process.env.FAKE_SHOP_PORT ?? 3890);
// Keep in sync with FAKE_SHOP in constants.ts.
const CLIENT_ID = "SWIAE2ESHOP";
const CLIENT_SECRET = "e2e-secret";
const TOKEN = "e2e-token";

const empty = { data: [], total: 0 };
const answers = {
  // The enabled admin worker is the finding the test looks for.
  "GET /api/_info/config": { version: "6.7.8.0", adminWorker: { enableAdminWorker: true } },
  "GET /api/_info/queue.json": [],
  "GET /api/_action/cache_info": {
    environment: "prod",
    httpCache: true,
    cacheAdapter: "CacheDecorator",
  },
  "POST /api/search/plugin": empty,
  "POST /api/search/app": empty,
  "POST /api/search/scheduled-task": empty,
  "POST /api/search/sales-channel-domain": empty,
};

async function readJson(request) {
  let body = "";
  for await (const chunk of request) body += chunk;
  try {
    return JSON.parse(body);
  } catch {
    return {};
  }
}

createServer(async (request, response) => {
  const { pathname } = new URL(request.url, "http://localhost");
  const send = (status, body) => {
    response.writeHead(status, { "Content-Type": "application/json" });
    response.end(JSON.stringify(body));
  };

  // The storefront; Playwright also waits for it.
  if (pathname === "/") return send(200, {});

  if (pathname === "/api/oauth/token") {
    const { client_id: id, client_secret: secret } = await readJson(request);
    return id === CLIENT_ID && secret === CLIENT_SECRET
      ? send(200, { access_token: TOKEN, expires_in: 600 })
      : send(401, { error: "invalid_client" });
  }

  const answer = answers[`${request.method} ${pathname}`];
  if (!answer) return send(404, {});
  if (request.headers.authorization !== `Bearer ${TOKEN}`) return send(401, {});
  return send(200, answer);
}).listen(PORT, "127.0.0.1");
