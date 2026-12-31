import { URL, fileURLToPath } from "node:url";
import { mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";

import tailwindcss from "@tailwindcss/vite";
import VueI18n from "@intlify/unplugin-vue-i18n/vite";
import Vue from "@vitejs/plugin-vue";
import IconsResolver from "unplugin-icons/resolver";
import Icons from "unplugin-icons/vite";
import Components from "unplugin-vue-components/vite";
import { defineConfig } from "vite";

// Chunk file name for a source module, from vite-ssg's SSR manifest.
function findChunk(source: string): string {
  const manifest = JSON.parse(
    readFileSync(resolve("dist/.vite/ssr-manifest.json"), "utf-8"),
  ) as Record<string, string[]>;
  const file = manifest[source]?.find((f) => f.endsWith(".js"));
  if (!file) throw new Error(`no chunk for ${source}`);
  return file.replace(/^\/assets\//, "");
}

function htmlFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = resolve(dir, entry.name);
    if (entry.isDirectory()) return entry.name === "assets" ? [] : htmlFiles(path);
    return entry.name.endsWith(".html") ? [path] : [];
  });
}

// A chunk plus every chunk it imports statically (the entry excluded).
function chunkClosure(file: string, seen = new Set<string>()): string[] {
  if (seen.has(file) || file.startsWith("app-")) return [...seen];
  seen.add(file);
  const code = readFileSync(resolve("dist/assets", file), "utf-8");
  for (const match of code.matchAll(
    /(?:^|[;\s}])import\s*(?:[^"'()]*?from\s*)?["']\.\/([^"']+\.js)["']/g,
  )) {
    chunkClosure(match[1], seen);
  }
  return [...seen];
}

const ssgRoutes = [
  "/",
  "/privacy",
  "/imprint",
  "/account/login",
  "/account/register",
  "/account/forgot-password",
];

export default defineConfig({
  plugins: [
    tailwindcss(),
    Vue(),
    // Compiles the locale JSON to message functions at build time, so the app
    // ships the vue-i18n runtime without its message compiler.
    VueI18n({
      include: fileURLToPath(new URL("./src/locales/**", import.meta.url)),
      // Messages are only used through useI18n()/$t, no <i18n> blocks.
      compositionOnly: true,
      fullInstall: true,
      // Docs pages keep HTML in a few messages (rendered with v-html).
      strictMessage: false,
      // Every message is precompiled, so the runtime needs no compiler.
      dropMessageCompiler: true,
    }),
    Components({
      resolvers: [
        IconsResolver({
          prefix: "icon",
        }),
      ],
    }),
    Icons({
      autoInstall: true,
      scale: 1,
    }),
  ],
  ssgOptions: {
    includedRoutes() {
      return ssgRoutes;
    },
    dirStyle: "nested",
    onFinished() {
      const siteUrl = "https://shopmon.fos.gg";
      const today = new Date().toISOString().split("T")[0];
      const sitemap = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${ssgRoutes.map((route) => `  <url>\n    <loc>${siteUrl}${route}</loc>\n    <lastmod>${today}</lastmod>\n  </url>`).join("\n")}
</urlset>`;
      writeFileSync(resolve("dist", "sitemap.xml"), sitemap);

      // Generate a clean SPA fallback for /app/* and /advisories/* routes so
      // users don't briefly see the SSG'd landing page before Vue hydrates.
      const indexHtml = readFileSync(resolve("dist", "index.html"), "utf-8");
      const appDivStart = indexHtml.indexOf('<div id="app"');
      const afterAppDiv = indexHtml.indexOf("<link", appDivStart);
      // The landing page's preloads (Home, DefaultLayout, ...) are useless
      // under /app; preload the app layout and its imports instead, so they
      // download alongside the entry rather than one round trip after it.
      const appPreloads = chunkClosure(findChunk("src/layouts/AppLayout.vue"))
        .map((file) => `<link rel="modulepreload" crossorigin href="/assets/${file}">`)
        .join("\n    ");
      const appFallback = (
        indexHtml.substring(0, appDivStart) +
        '<div id="app" class="h-full"></div>\n' +
        indexHtml.substring(afterAppDiv)
      )
        .replace(/\s*<link rel="modulepreload"[^>]*>/g, "")
        .replace(/(<script type="module"[^>]*><\/script>)/, `$1\n    ${appPreloads}`);
      for (const dir of ["app", "advisories"]) {
        mkdirSync(resolve("dist", dir), { recursive: true });
        writeFileSync(resolve("dist", dir, "index.html"), appFallback);
      }

      // German messages are a lazy chunk; start fetching it with the entry
      // for visitors who use German, so it costs no extra round trip.
      const dePreload = `<script>try{var l=localStorage.getItem("shopmon-locale")||navigator.language.split("-")[0];if(l==="de"){var p=document.createElement("link");p.rel="modulepreload";p.href="/assets/${findChunk("src/locales/de.json")}";document.head.appendChild(p)}}catch(e){}</script>`;
      for (const file of htmlFiles(resolve("dist"))) {
        const html = readFileSync(file, "utf-8");
        writeFileSync(file, html.replace("</title>", `</title>\n    ${dePreload}`));
      }
    },
  },
  ssr: {
    noExternal: [/vue-i18n/],
  },
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  server: {
    allowedHosts: true,
    proxy: {
      "/api": {
        target: process.env.SHOPMON_API_URL || "https://shopmon.fos.gg",
        changeOrigin: true,
      },
    },
  },
  preview: {
    allowedHosts: true,
    proxy: {
      "/api": {
        target: process.env.SHOPMON_API_URL || "https://shopmon.fos.gg",
        changeOrigin: true,
      },
    },
  },
});
