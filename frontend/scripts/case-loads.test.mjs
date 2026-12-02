import "./render-support.mjs";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const { onceLimited } = await import("../src/lib/api/client.ts");
const read = (p) => readFileSync(new URL(p, import.meta.url), "utf8");
const tick = () => new Promise((r) => setTimeout(r, 0));

test("each case is fetched once and at most four at a time (#1079)", async () => {
  const load = onceLimited(4);
  let running = 0;
  let peak = 0;
  let calls = 0;
  const gates = [];
  const fetchOne = (id) => () => {
    calls++;
    running++;
    peak = Math.max(peak, running);
    return new Promise((res) => gates.push(() => { running--; res(id); }));
  };
  const ids = Array.from({ length: 16 }, (_, i) => `case_${i}`);
  const all = Promise.all(ids.map((id) => load(id, fetchOne(id))));
  const again = load("case_0", fetchOne("case_0"));
  await tick();
  assert.equal(calls, 4);
  while (gates.length) {
    gates.shift()();
    await tick();
    await tick();
  }
  assert.deepEqual(await all, ids);
  assert.equal(await again, "case_0");
  assert.equal(calls, 16, "the second load of case_0 reused the first");
  assert.equal(peak, 4);
});

test("a failed load is tried again by the next caller", async () => {
  const load = onceLimited(4);
  await assert.rejects(load("x", () => Promise.reject(new Error("down"))));
  assert.equal(await load("x", () => Promise.resolve("ok")), "ok");
});

test("only explicit card details use the shared full-case loader", () => {
  const client = read("../src/lib/api/client.ts");
  const home = read("../src/components/op/screens/cases-home.tsx");
  assert.match(client, /exampleCase:/);
  const fallback = client.slice(client.indexOf("publicDemoCases:"), client.indexOf("  getCase:"));
  assert.doesNotMatch(fallback, /exampleCase|\/cases\//);
  assert.match(fallback, /map\(publicDemoRow\)/);
  assert.match(home, /api\.exampleCase\(c\.id\)/);
  assert.doesNotMatch(home, /api\.getCase\(c\.id\)/);
});
