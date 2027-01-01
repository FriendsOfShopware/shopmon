import { URL, fileURLToPath } from "node:url";
import Vue from "@vitejs/plugin-vue";
import IconsResolver from "unplugin-icons/resolver";
import Icons from "unplugin-icons/vite";
import Components from "unplugin-vue-components/vite";
import { defineConfig } from "vitest/config";

const nodeUnitSpecs = [
  "src/helpers/**/*.{test,spec}.{js,mjs,ts,mts}",
  "src/api/**/*.{test,spec}.{js,mjs,ts,mts}",
  "src/composables/useAlert.spec.ts",
  "src/composables/useAccountShops.spec.ts",
  "src/composables/useAccountExtensions.spec.ts",
  "src/composables/useNotifications.spec.ts",
];

const sharedAlias = {
  "@": fileURLToPath(new URL("./src", import.meta.url)),
};

export default defineConfig({
  resolve: {
    alias: sharedAlias,
  },
  test: {
    // Reuse a single jsdom / Node VM context per worker thread while keeping
    // per-file module isolation. Avoids instantiating jsdom 50+ times per run.
    pool: "vmThreads",
    globals: true,
    // Node >=24 ships a native experimental localStorage that warns on access
    // when no --localstorage-file is given. Disable it so jsdom provides its own.
    execArgv: ["--no-experimental-webstorage"],
    coverage: {
      provider: "v8",
      reporter: ["text", "json", "html", "lcov"],
      exclude: ["node_modules/", "src/**/*.d.ts", "src/**/__tests__/**"],
    },
    projects: [
      {
        resolve: {
          alias: sharedAlias,
        },
        test: {
          name: "node",
          environment: "node",
          globals: true,
          include: nodeUnitSpecs,
          exclude: ["node_modules", "dist", ".idea", ".git", ".cache"],
        },
      },
      {
        plugins: [
          Vue(),
          Components({
            dts: false,
            resolvers: [
              IconsResolver({
                prefix: "icon",
              }),
            ],
          }),
          Icons({
            autoInstall: false,
            scale: 1,
          }),
        ],
        resolve: {
          alias: sharedAlias,
        },
        server: {
          // Dashboard.spec.ts compares its texts with the actions in the API.
          fs: { allow: [".."] },
        },
        test: {
          name: "dom",
          environment: "jsdom",
          globals: true,
          include: ["src/**/*.{test,spec}.{js,mjs,ts,mts,jsx,tsx}"],
          exclude: ["node_modules", "dist", ".idea", ".git", ".cache", ...nodeUnitSpecs],
          setupFiles: ["./src/test-setup.ts"],
        },
      },
    ],
  },
});
