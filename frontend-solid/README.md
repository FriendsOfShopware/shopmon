# Shopmon frontend: Solid 2 prototype

A throwaway port of one slice of `frontend/` to Solid 2, built to decide whether
a full port is worth it. Not wired into the Go server or CI.

## What is ported

| Vue source | Solid port |
| --- | --- |
| `layouts/LoginLayout.vue`, `views/auth/Login.vue` | `src/layouts/LoginLayout.tsx`, `src/views/Login.tsx` (prerendered at build time, then hydrated) |
| `layouts/AppLayout.vue`, `components/layout/OrganizationSwitcher.vue` | `src/layouts/AppLayout.tsx` (sidebar, org switcher, user menu, notifications popover, auth guard) |
| `views/shop/ListShops.vue` | `src/views/ListShops.tsx` |
| shadcn `ui/` button, card, input, badge, separator, label, dropdown-menu, popover, sheet, sidebar | `src/components/ui/*` on Kobalte 2 |
| `vue-i18n` | `src/i18n.ts` on `@solid-primitives/i18n`, reading the same `en.json` / `de.json` |
| `vee-validate` | `src/lib/form.ts` (zod, about 70 lines) |
| composables (session, alert, shops, environments, notifications, dark mode, locale) | `src/state/*` |

Shared, framework-free code (`api/generated`, `helpers`, locales, `app.css`,
`public/`) is imported from `../frontend` unchanged. `@/i18n` is aliased to the
Solid translator, which exposes `i18n.global.t/te` so the shared helpers work.

Left out: the What's new modal, impersonation banner, sidebar tooltips, and every
route other than `/account/login` and `/app/shops` (they show a placeholder).

## Run it

```sh
npm install
npm run build                       # client build, SSR build, prerender of /account/login
node scripts/bench/serve.mjs dist 4173
SHOPMON_API_URL=http://127.0.0.1:5789 npm run dev   # dev server against a local API
```

`scripts/bench/` has the checks used for the numbers below: `check.cjs` (login,
validation, hydration, sign-in, shop list, menus, sidebar collapse against a
mocked API), `guard.cjs` (redirect when signed out, locale switch), `measure.mjs`
(gzip sizes per page), `perf.cjs` (time to render N shops at 4x CPU throttling),
`attrib.cjs` (bytes per package from sourcemaps).

## Results (2026-12-31, solid-js 2.0.6, Vue 3.5.48)

Vue numbers come from the same slice built out of `frontend/`: routes outside the
slice replaced by a placeholder, What's new modal and impersonation banner stubbed,
only `/account/login` prerendered.

| JS, gzip -9 | Vue slice | Solid slice | Change |
| --- | --- | --- | --- |
| All JS | 246.0 KB | 206.7 KB | -16% |
| Login page (entry + route chunk) | 237.1 KB | 204.6 KB | -14% |
| `/app/shops` (entry + route chunk) | 199.7 KB | 180.1 KB | -10% |
| CSS | 18.1 KB | 10.3 KB | (beasties inlining differs, not comparable) |
| Hello world, framework only | 24.2 KB | 13.4 KB | -45% |

Most of each bundle is the same in both and doesn't change with the framework:
the en and de locale files (about 54 KB gz together, both always loaded), zod
(about 75 KB minified), the generated API client and tailwind-merge. The parts
that do change: reka-ui (128 KB min) vs Kobalte (83 KB), vue-i18n + intlify
(62 KB) vs a 1 KB translator, vee-validate (34 KB) vs 70 lines. Solid 2's own
runtime (`@solidjs/signals` + `@solidjs/web` + `solid-js`, about 130 KB min) is
larger than Vue's (`runtime-core` + `reactivity` + `runtime-dom`, about 78 KB),
which eats much of the saving.

Render time for `/app/shops`, navigation start until the last card shows, mocked
API, 4x CPU throttle, median of 5:

| Shops | Vue (current code) | Vue (Map lookup) | Solid (Map lookup) |
| --- | --- | --- | --- |
| 200 | 1,935 ms, 21.5 MB heap | 1,514 ms, 15.5 MB | 1,143 ms, 8.9 MB |
| 1,000 | 14,885 ms, 202 MB heap | 5,101 ms, 55 MB | 2,581 ms, 26.6 MB |

The current Vue code looks up each shop's environment with `environments.find()`
inside the template, which is quadratic over reactive proxies. Replacing it with
a computed `Map` is a 10-line fix in Vue that gets most of the gain without a port.

## Ecosystem status for Solid 2 (checked on npm, 2026-12-31)

| Need | Vue today | Solid 2 option | Status |
| --- | --- | --- | --- |
| Core | vue 3.5 | solid-js 2.0.6, @solidjs/web | Stable since 2026-11-17 |
| Router | vue-router 5 | @solidjs/router 2.0.1 | Stable; new config-object API, no global guards |
| Prerender | vite-ssg | @solidjs/vite-plugin 3 + own script | Works; SolidStart 2.2.6 still targets Solid 1 |
| Head | @unhead/vue | @solidjs/meta 2.0.0 | Stable |
| i18n | vue-i18n | @solid-primitives/i18n 3.0.2 | Stable; plural/placeholder parsing is ours |
| Headless UI | reka-ui (shadcn-vue) | @kobalte/core 2.2.0, @ark-ui/solid 6 (next) | Kobalte stable; shadcn classes need re-mapping |
| Forms | vee-validate | @tanstack/solid-form 2.0 alpha | No stable option; hand-rolled here |
| Tables | @tanstack/vue-table | @tanstack/solid-table 9.3.8 | Broken on Solid 2 (imports `solid-js/web`, `createComputed`, `batch`) |
| Toasts | vue-sonner | solid-sonner 1.0.0 | Stable |
| Icons | unplugin-icons | unplugin-icons (solid compiler) | Works |
| Charts | chart.js | chart.js | Framework-free, works |
| Unit tests | @vue/test-utils (58 spec files) | @solidjs/testing-library 1.0 rc | Release candidate |

## Friction found while porting

- The router README says a server render with no request follows `memoryHistory(url)`.
  In 2.0.1 it ignores the history on the server; pass `<Router url>` instead.
- `lazy()` routes need Vite's manifest passed to `renderToStream`, or SSR throws.
- `onSettled` in a layout fired before an async memo settled, so the auth
  redirect kicked signed-in users out on a fresh load. A two-phase
  `createEffect` that reads the memo fixed it.
- Writes are batched until the next microtask: code that writes then reads
  (the session fetch) needs `flush()`.
- Kobalte uses `data-expanded`/`data-closed`, not reka's `data-state`, so every
  shadcn animation class needs editing.
