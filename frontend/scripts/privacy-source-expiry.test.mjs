import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { test } from "node:test";
import { freshSourceDraft } from "../src/lib/privacy-source.ts";

const client = new URL("../src/lib/api/client.ts", import.meta.url).href;
const registerTs = new URL("./register-ts-loader.mjs", import.meta.url).href;

function run(script) {
  const code = `import { prepareSourceRequest, sourceReferenceExpired } from ${JSON.stringify(client)};\n${script}`;
  const r = spawnSync(process.execPath, ["--import", registerTs, "--no-warnings", "--input-type=module", "-e", code], { encoding: "utf8" });
  assert.equal(r.status, 0, r.stderr || r.stdout);
  return JSON.parse(r.stdout);
}

test("expired reference fails before transport without changing the edited draft", () => {
  const out = run(`
    const product = { name: "Edited draft", components: [{ name: "Motor", made_in: "Mexico" }] };
    const body = { source_id: "src_" + "a".repeat(40), source_expires_at: "2026-01-01T00:00:00Z", product };
    const now = Date.parse("2026-01-01T00:31:00Z");
    let message = "";
    try { prepareSourceRequest(body, now); } catch (e) { message = e.message; }
    console.log(JSON.stringify({ message, same: body.product === product, made_in: product.components[0].made_in, expired: sourceReferenceExpired(body.source_id, body.source_expires_at, now) }));`);
  assert.match(out.message, /expired.*edits are kept/i);
  assert.equal(out.same, true);
  assert.equal(out.made_in, "Mexico");
  assert.equal(out.expired, true);
});

test("explicit refresh submits the edited data as a new upload, not a renewal of the expired reference", () => {
  const product = { name: "Edited", plants: [{ country: "Mexico" }] };
  const old = { source_id: "src_" + "b".repeat(40), source_expires_at: "2026-01-01T00:00:00Z", product, facts: "New explicit facts" };
  const fresh = freshSourceDraft(old);
  assert.equal(fresh.source_id, undefined);
  assert.equal(fresh.source_expires_at, undefined);
  assert.equal(fresh.product, product);
  assert.equal(fresh.facts, old.facts);
  assert.ok(old.source_id);
});

test("active reference expiry stays client-only and legacy requests are unchanged", () => {
  const out = run(`
    const body = { source_id: "src_" + "a".repeat(40), source_expires_at: "2026-01-01T01:00:00Z", product: { name: "same" } };
    const wire = prepareSourceRequest(body, Date.parse("2026-01-01T00:00:00Z"));
    console.log(JSON.stringify({ id: wire.source_id, wireExpiry: wire.source_expires_at ?? null, kept: body.source_expires_at, legacy: prepareSourceRequest({ facts: "legacy" }) }));`);
  assert.equal(out.id, "src_" + "a".repeat(40));
  assert.equal(out.wireExpiry, null);
  assert.equal(out.kept, "2026-01-01T01:00:00Z");
  assert.deepEqual(out.legacy, { facts: "legacy" });
});
