import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

// #1319: a move priced on duty, with a moved group whose cost at the new plant
// was not given, says so instead of showing the net as if fully costed.
const { costsNotGivenLine } = await import("../src/components/op/ops-view.ts");

test("no note when every moved group was costed", () => {
  assert.equal(costsNotGivenLine({}), null);
  assert.equal(costsNotGivenLine({ costs_not_given: [] }), null);
});

test("names the groups whose extra cost is not counted", () => {
  const line = costsNotGivenLine({ costs_not_given: ["pcba", "housing"] });
  assert.match(line, /^Extra cost not given for /);
  assert.match(line, /not counted/);
  assert.match(line, /Money inputs/);
  assert.match(line, /^Extra cost not given for \S.*, \S.*, so it is not counted\./);
});
