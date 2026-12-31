// Prerenders the public routes of the slice into dist/, then writes an empty
// shell for /app/* (client-rendered), mirroring vite-ssg's output layout.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";

const routes = ["/account/login"];
const template = readFileSync(resolve("dist/index.html"), "utf-8");
const manifest = JSON.parse(readFileSync(resolve("dist/.vite/manifest.json"), "utf-8"));
const { renderPage } = await import(resolve("dist-server/entry-server.js"));

for (const url of routes) {
  const { html, head } = await renderPage(url, manifest);
  const page = template.replace("<title>Shopmon</title>", "").replace("<!--app-head-->", head).replace("<!--app-html-->", html);
  const dir = resolve("dist", `.${url}`);
  mkdirSync(dir, { recursive: true });
  writeFileSync(resolve(dir, "index.html"), page);
  console.log(`prerendered ${url} (${(page.length / 1024).toFixed(1)} KB)`);
}

const shell = template.replace("<!--app-head-->", "").replace("<!--app-html-->", "");
mkdirSync(resolve("dist/app"), { recursive: true });
writeFileSync(resolve("dist/app/index.html"), shell);
writeFileSync(resolve("dist/index.html"), shell);
