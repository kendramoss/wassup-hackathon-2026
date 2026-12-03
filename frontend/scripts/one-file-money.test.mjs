import "./render-support.mjs";
import assert from "node:assert/strict";
import { afterEach, test } from "node:test";

// #1328: one parts list carries every plant's money; a money file on its own
// says where its numbers go.
const { MONEY_FILE } = await import("../src/components/op/business/business-bom-drop.tsx");
const { prefillMoney } = await import("../src/components/op/money-prefill.tsx");

const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
});

test("a money file is told to put its numbers in the parts list", () => {
  assert.match(MONEY_FILE, /money file, not a parts list/);
  assert.match(MONEY_FILE, /Unit cost in <country> \(USD\)/);
  assert.match(MONEY_FILE, /Duty rate <country> \(%\)/);
  assert.doesNotMatch(MONEY_FILE, /type the second plant/);
});

test("duty rates from the file are named among the numbers the file filled", async () => {
  globalThis.fetch = async () =>
    new Response(JSON.stringify({ economics: { illustrative: true, duty_rates: { China: 0.164, Malaysia: 0.139 } }, duty_sources: { China: "given", Malaysia: "given" } }), { status: 200, headers: { "Content-Type": "application/json" } });
  const product = { name: "Hair dryer", plants: [{ id: "zhongshan_plant", name: "Zhongshan plant", country: "China" }], components: [], operations: [] };
  const e = { illustrative: true, duty_rates: { China: 0.164, Malaysia: 0.139 }, group_costs: { motor: { zhongshan_plant: 1, johor_plant: 1 } } };
  const r = await prefillMoney(product, e, { group_costs: "file", duty_rates: "file", annual_import_value_usd: "file" });
  assert.deepEqual(r.filled.fromFile.sort(), ["duty rates", "imports a year", "yearly cost of each group"]);
  assert.equal(r.economics.duty_rates.China, 0.164, "the file's rate is kept");
});
