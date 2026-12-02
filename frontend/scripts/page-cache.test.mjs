// #1189: the examples stay in memory for the tab; a failed load is never kept.
import { test } from "node:test";
import assert from "node:assert/strict";

const { peek, has, put, load, forget } = await import("../src/lib/page-cache.ts");

test("a loaded answer is kept and shared; one request per key at a time", async () => {
  forget();
  let calls = 0;
  const slow = () => new Promise((ok) => setTimeout(() => ok(++calls), 5));
  const [a, b] = await Promise.all([load("k", slow), load("k", slow)]);
  assert.equal(a, 1);
  assert.equal(b, 1);
  assert.equal(calls, 1);
  assert.equal(peek("k"), 1);
  assert.ok(has("k"));
});

test("a failure is passed on and keeps the last good answer", async () => {
  forget();
  put("k", "good");
  await assert.rejects(load("k", () => Promise.reject(new Error("down"))), /down/);
  assert.equal(peek("k"), "good");
  await assert.rejects(load("n", () => Promise.reject(new Error("down"))));
  assert.equal(has("n"), false);
});

test("forget drops keys by prefix", () => {
  forget();
  put("examples:a", 1);
  put("other", 2);
  forget("examples:");
  assert.equal(has("examples:a"), false);
  assert.equal(peek("other"), 2);
});
