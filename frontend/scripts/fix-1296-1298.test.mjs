import assert from "node:assert/strict";
import { test } from "node:test";
import "./render-support.mjs";

const { sureLine } = await import("../src/lib/sure-line.ts");
const { costSplit } = await import("../src/lib/cost-split.ts");
const { editDraft } = await import("../src/lib/scenario-drafts.ts");

// #1298: a review answer never shows a value at or above the shown bar.
test("sureLine never says a person checks an answer at the bar", () => {
  assert.equal(sureLine(0.895, 0.9, "needs_review"), "89% sure. It answers on its own from 90%, so a person checks this one.");
  assert.equal(sureLine(0.5, 0.9, "needs_review"), "50% sure. It answers on its own from 90%, so a person checks this one.");
  assert.equal(sureLine(0.9, 0.9, "auto"), "90% sure. It answers on its own from 90%.");
  assert.equal(sureLine(0.95, 0.9, "needs_review"), "95% sure. A person checks this one.");
  assert.equal(sureLine(0.9, 0.9, "needs_review"), "90% sure. A person checks this one.");
});

// #1296: a negative extra cost reads as a lower cost, never a double minus.
test("costSplit words a saving without a double minus", () => {
  const money = (v) => (v < 0 ? `−$${Math.abs(v) / 1000}k` : `$${v / 1000}k`);
  assert.equal(costSplit(0, -20000, money), "$0k less tax + $20k lower cost");
  assert.equal(costSplit(30000, 10000, money), "$30k less tax − $10k extra cost");
  assert.doesNotMatch(costSplit(0, -20000, money), /− −/);
});

// #1296: an edited move renames its label unless the user typed one.
test("editDraft follows the move unless the label is the user's", () => {
  const c = { product: { name: "Heat gun", plants: [{ id: "cn", country: "China" }, { id: "th", country: "Thailand" }], components: [], operations: [] } };
  const d = { label: "Motor-fan assembly moved to Thailand", mode: "move", groups: ["motor_fan_assembly"], plant: "th", facts: "", stored: { name: "x" } };
  const moved = editDraft(c, d, { groups: ["housing_moulding"], plant: "cn" });
  assert.match(moved.label, /moved to China$/);
  assert.doesNotMatch(moved.label, /motor/i);
  assert.equal(moved.stored, undefined);
  const own = editDraft(c, { ...d, label: "My plan", ownLabel: true }, { plant: "cn" });
  assert.equal(own.label, "My plan");
});
