// Sizes a built dist/: all JS, and the JS a page fetches before its route
// renders (entry script + modulepreloads in its HTML, plus the route chunk).
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { gzipSync, brotliCompressSync } from "node:zlib";
const [dist, ...pages] = process.argv.slice(2);
const gz = (b) => gzipSync(b, { level: 9 }).length;
const br = (b) => brotliCompressSync(b).length;
const kb = (n) => (n / 1024).toFixed(1);
const assets = readdirSync(join(dist, "assets"));
const js = assets.filter((f) => f.endsWith(".js"));
let raw = 0, g = 0, b = 0;
for (const f of js) { const buf = readFileSync(join(dist, "assets", f)); raw += buf.length; g += gz(buf); b += br(buf); }
console.log(`all JS: ${js.length} files, ${kb(raw)} KB min, ${kb(g)} KB gz, ${kb(b)} KB br`);
const css = assets.filter((f) => f.endsWith(".css")).reduce((s, f) => s + gz(readFileSync(join(dist, "assets", f))), 0);
console.log(`all CSS gz: ${kb(css)} KB`);
for (const spec of pages) {
  const [html, ...extra] = spec.split("+");
  const doc = readFileSync(join(dist, html), "utf-8");
  const files = new Set([...doc.matchAll(/(?:src|href)="\/assets\/([^"]+\.js)"/g)].map((m) => m[1]));
  for (const pat of extra) for (const f of js) if (f.startsWith(pat + "-")) files.add(f);
  let r = 0, z = 0;
  for (const f of files) { const buf = readFileSync(join(dist, "assets", f)); r += buf.length; z += gz(buf); }
  console.log(`${spec}: ${kb(r)} KB min, ${kb(z)} KB gz  [${[...files].join(", ")}]`);
}
