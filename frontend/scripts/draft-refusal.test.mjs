import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

// #1333: the Draft step showed a bare "Invalid input" when the server refused
// the chosen plan. The server now names why with a fixed code; the step says it
// in plain words and offers step 3 or the current setup instead.

const { draftRefusal } = await import("../src/components/op/screens/draft-step.tsx");
const { ApiError } = await import("../src/lib/api/client.ts");

const refused = (m) => new ApiError(m, 400, "invalid_input", false);

test("each draft refusal code gets a plain sentence", () => {
  assert.equal(draftRefusal(refused("invalid input: move_key:not_found")), "This plan is not in your latest plan search.");
  assert.equal(draftRefusal(refused("invalid input: plan:missing")), "This case has no plan search yet.");
  assert.equal(draftRefusal(refused("invalid input: move_key:rejected")), "This plan did not pass the check, so it can't be drafted.");
  assert.equal(draftRefusal(refused("invalid input: target:not_compared")), "This country is not in your latest country comparison.");
});

test("other errors keep the ordinary error box", () => {
  assert.equal(draftRefusal(refused("invalid input")), null);
  assert.equal(draftRefusal(new ApiError("move_key:not_found", 500, "internal", true)), null);
  assert.equal(draftRefusal(new Error("move_key:not_found")), null);
  assert.equal(draftRefusal(null), null);
});
