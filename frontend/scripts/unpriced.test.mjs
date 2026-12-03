import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
const { unpricedReason } = await import("../src/lib/unpriced.ts");

test("an unpriced move with an import value but no duty rates asks for duty rates (#1307)", () => {
  assert.equal(unpricedReason(true, undefined, "China", "Vietnam"), "Add duty rates to see the saving");
  assert.equal(unpricedReason(true, { China: 0.307 }, "China", "Vietnam"), "Add duty rates to see the saving");
  assert.equal(unpricedReason(true, { China: 0.307, Vietnam: 0.057 }, null, "Vietnam"), "Add duty rates to see the saving");
});

test("with both rates the missing input is the moved parts' costs; with no import value, the import value", () => {
  assert.equal(unpricedReason(true, { China: 0.307, Vietnam: 0.057 }, "China", "Vietnam"), "Add costs for the moved parts to see the saving");
  assert.equal(unpricedReason(false, undefined, "China", "Vietnam"), "Add import value to see the saving");
});

test("the plan card says why the yearly saving is not calculated", async () => {
  const src = await readFile(new URL("../src/components/op/screens/plan-step.tsx", import.meta.url), "utf8");
  assert.match(src, /Not calculated<\/p>\s*<p[^>]*>\{unpricedReason\(hasImportValue, rates, from, target\)\}/);
  assert.match(src, /rates=\{c\.economics\?\.duty_rates\}/);
});
