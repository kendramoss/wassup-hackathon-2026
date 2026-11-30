import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const read = (p) => readFileSync(new URL(`../src/app/technical/developers/${p}`, import.meta.url), "utf8");
const ui = read("dev-ui.tsx");

test("every code block shares one labelled, wrapping, focusable block", () => {
  const blocks = [...ui.matchAll(/<pre\b[^>]*>/g)].map(([block]) => block);
  assert.equal(blocks.length, 1);
  assert.match(blocks[0], /tabIndex=\{0\}/);
  assert.match(blocks[0], /aria-label=\{label\}/);
  const css = read("dev.css");
  assert.match(css, /\.dev-code pre \{[^}]*white-space: pre-wrap; overflow-wrap: anywhere;/);
  for (const p of ["quickstart.tsx", "mcp/setup.tsx", "tools/picker.tsx", "rest/picker.tsx", "quickstart/page.tsx"]) {
    assert.doesNotMatch(read(p), /<pre\b/, p);
  }
});

test("copy controls announce completion and the scrollable lists are keyboard reachable", () => {
  assert.match(ui, /aria-label=\{`Copy \$\{label\}`\} onClick=\{onCopy\}/);
  assert.match(ui, /role="status" className="sr-only">\{status\}/);
  assert.match(read("tools/picker.tsx"), /role="region" aria-label="Tools" tabIndex=\{0\}/);
  assert.match(read("rest/picker.tsx"), /role="region" aria-label="Endpoints" tabIndex=\{0\}/);
  assert.match(read("dev.css"), /\.dev :focus-visible \{ outline: 2px solid var\(--ok\);/);
  assert.doesNotMatch(ui + read("dev.css"), /outline-none|outline: none/);
});

test("phones get 44 px controls below 640 px", () => {
  assert.match(read("dev.css"), /@media \(max-width: 639px\) \{[^@]*\.dev-btn, \.dev-tabs button, \.dev-li, \.dev-code header button \{ min-height: 44px; \}/);
  // The top bar is the site's one bar now (site-bar.css).
  const bar = readFileSync(new URL("../src/components/op/site-bar.css", import.meta.url), "utf8");
  assert.match(bar, /@media \(max-width: 639px\) \{[^@]*\.site-nav > a, \.site-ddb, \.site-btn \{ min-height: 44px; \}/);
});
