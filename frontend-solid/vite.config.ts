import { fileURLToPath, URL } from "node:url";

import solid from "@solidjs/vite-plugin";
import tailwindcss from "@tailwindcss/vite";
import Icons from "unplugin-icons/vite";
import { defineConfig } from "vite";

// Prototype: shared, framework-agnostic code (generated API client, helpers,
// locales, CSS) is imported straight from the Vue app so both builds compare
// like for like. `@/i18n` is redirected to the Solid translator so the shared
// helpers that call `i18n.global.t` keep working.
const vueSrc = fileURLToPath(new URL("../frontend/src", import.meta.url));

export default defineConfig({
  plugins: [tailwindcss(), solid({ ssr: true }), Icons({ compiler: "solid", scale: 1 })],
  publicDir: "../frontend/public",
  // The prerender passes Vite's manifest to renderToStream so lazy() routes
  // can emit their chunk links.
  build: { manifest: true },
  resolve: {
    alias: [
      { find: /^@\/i18n$/, replacement: fileURLToPath(new URL("./src/i18n.ts", import.meta.url)) },
      { find: /^@\//, replacement: `${vueSrc}/` },
      { find: /^~\//, replacement: fileURLToPath(new URL("./src/", import.meta.url)) },
    ],
  },
  server: {
    proxy: {
      "/api": { target: process.env.SHOPMON_API_URL || "https://shopmon.fos.gg", changeOrigin: true },
    },
  },
});
