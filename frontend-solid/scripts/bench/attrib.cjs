// Attributes minified JS bytes to source groups using sourcemaps.
const { SourceMapConsumer } = require(process.argv[2] + "/node_modules/source-map-js");
const fs = require("fs"), path = require("path");
const dir = path.join(process.argv[3], "assets");
const groups = {};
function group(src) {
  if (!src) return "(unmapped)";
  if (/locales\/(en|de)\.json/.test(src)) return "locales json";
  if (/api\/generated/.test(src)) return "generated API client";
  const m = src.match(/node_modules\/((?:@[^/]+\/)?[^/]+)/);
  if (m) return m[1];
  if (/frontend\/src\/(helpers|lib|composables)\//.test(src) && !/frontend-solid/.test(src)) return "shared helpers";
  if (/~icons|virtual:icons|iconify/.test(src)) return "icons";
  return "app code";
}
for (const f of fs.readdirSync(dir).filter((f) => f.endsWith(".js"))) {
  const code = fs.readFileSync(path.join(dir, f), "utf8");
  const mapFile = path.join(dir, f + ".map");
  if (!fs.existsSync(mapFile)) continue;
  const smc = new SourceMapConsumer(JSON.parse(fs.readFileSync(mapFile, "utf8")));
  const lines = code.split("\n");
  const mappings = [];
  smc.eachMapping((m) => mappings.push(m));
  mappings.sort((a, b) => a.generatedLine - b.generatedLine || a.generatedColumn - b.generatedColumn);
  for (let i = 0; i < mappings.length; i++) {
    const m = mappings[i], n = mappings[i + 1];
    const end = n && n.generatedLine === m.generatedLine ? n.generatedColumn : lines[m.generatedLine - 1].length;
    const g = group(m.source);
    groups[g] = (groups[g] || 0) + (end - m.generatedColumn);
  }
}
const total = Object.values(groups).reduce((a, b) => a + b, 0);
for (const [k, v] of Object.entries(groups).sort((a, b) => b[1] - a[1]).slice(0, 18)) console.log(`${(v / 1024).toFixed(1).padStart(7)} KB  ${k}`);
console.log(`${(total / 1024).toFixed(1).padStart(7)} KB  total mapped`);
