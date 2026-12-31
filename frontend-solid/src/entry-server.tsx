import { generateHydrationScript, renderToStream, type AssetManifest } from "@solidjs/web";

import { App } from "./App";

export async function renderPage(url: string, manifest: AssetManifest) {
  let head = "";
  const html = await renderToStream(() => <App url={url} />, {
    manifest,
    onHead: (h: string) => {
      head = h;
    },
  });
  return { html: String(html), head: head + generateHydrationScript() };
}
