import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { createElement as h } from "react";
import { renderToStaticMarkup } from "react-dom/server";

// #1344: moves whose precedent check could not finish say so and offer a
// re-check, instead of a bare "Check failed".
const { NotCheckedBanner } = await import("../src/components/op/ops-result.tsx");
const { outcomeLabels, planCheckWords } = await import("../src/lib/plan-check.ts");

test("nothing when every move was checked", () => {
  assert.equal(renderToStaticMarkup(h(NotCheckedBanner, { count: 0, onRun: () => {} })), "");
});

test("counts the moves and offers a re-check that keeps checked moves", () => {
  const one = renderToStaticMarkup(h(NotCheckedBanner, { count: 1, onRun: () => {} }));
  assert.match(one, /1 move was not checked: the model provider was busy/);
  assert.match(one, /Re-check this move/);
  assert.match(one, /Moves already checked are kept/);
  const three = renderToStaticMarkup(h(NotCheckedBanner, { count: 3, onRun: () => {} }));
  assert.match(three, /3 moves were not checked/);
  assert.match(three, /Re-check these 3 moves/);
});

test("a viewer sees the note but cannot re-check", () => {
  const html = renderToStaticMarkup(h(NotCheckedBanner, { count: 2, onRun: () => {}, readOnly: true }));
  assert.match(html, /disabled=""/);
});

test("the chip says the move was not checked, not that it failed", () => {
  assert.equal(outcomeLabels.check_failed, "Not checked");
  assert.equal(planCheckWords({ shown: false, rejection_kind: "check_failed", rejection_reason: "precedent check failed: model provider unavailable" }).chip, "Not checked");
});
