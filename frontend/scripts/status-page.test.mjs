import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import "./render-support.mjs";

const { readStatus } = await import("../src/lib/status.ts");
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");
const view = read("../src/components/op/status-view.tsx");
const landing = read("../src/components/op/landing/landing.tsx");
const copySrc = read("../src/lib/copy.ts");

test("a healthy snapshot reads as operational with its components", () => {
  const s = readStatus({ status: "operational", checked_at: "2026-12-01T10:00:00Z", components: [{ name: "case_store", status: "operational" }], slos: [] });
  assert.equal(s.status, "operational");
  assert.equal(s.checkedAt, "2026-12-01T10:00:00Z");
  assert.deepEqual(s.components, [{ name: "case_store", status: "operational" }]);
});

test("unknown and degraded stay as reported", () => {
  const u = readStatus({ status: "unknown", components: [{ name: "model", status: "unknown" }] });
  assert.equal(u.status, "unknown");
  assert.equal(u.checkedAt, null);
  assert.equal(readStatus({ status: "degraded", components: [{ name: "model", status: "degraded" }] }).components[0].status, "degraded");
});

test("an unexpected level or shape never shows as operational", () => {
  assert.equal(readStatus({ status: "ok", components: [{ name: "model", status: "fine" }] }).status, "unknown");
  assert.equal(readStatus({ status: "ok", components: [{ name: "model", status: "fine" }] }).components[0].status, "unknown");
  assert.equal(readStatus({}).status, "unknown");
  assert.equal(readStatus(null), null);
  assert.equal(readStatus("operational"), null);
  assert.equal(readStatus({ status: "operational", checked_at: "soon" }).checkedAt, null);
});

test("the page reads /api/v1/status, handles loading and error, and invents no uptime", () => {
  assert.match(view, /fetch\("\/api\/v1\/status", \{ cache: "no-store" \}\)/);
  assert.match(view, /kind: "loading"/);
  assert.match(view, /kind: "error"/);
  assert.match(view, /onClick=\{retry\}/);
  assert.doesNotMatch(view.replace(/^\s*\/\/.*$/gm, ""), /slos|uptime|SLA|objective/i);
  const status = copySrc.slice(copySrc.indexOf("  status: {"), copySrc.indexOf("  legal: {"));
  assert.doesNotMatch(status, /uptime|\d+(\.\d+)?%|SLA/i);
});

test("the footer links to /status", () => {
  assert.match(landing, /<Link href="\/status">\{copy\.status\.footer\}<\/Link>/);
});
