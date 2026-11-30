import assert from "node:assert/strict";
import { test } from "node:test";
import { sourceReference, withSourceReference } from "../src/lib/privacy-source.ts";
import { readFileSync } from "node:fs";
import { routeFor } from "../src/lib/media-upload.ts";

test("PDF uploads go through the authenticated source preparation boundary", () => { assert.deepEqual(routeFor([{name:"private.pdf",type:"application/pdf",size:100}]),{route:"source"}); });

test("current developer examples never send originals or expose human capabilities",()=>{const examples=readFileSync(new URL("../src/app/technical/developers/examples.ts",import.meta.url),"utf8");assert.doesNotMatch(examples,/case_access_key|mime_type|sample-token|complete base64/);assert.match(examples,/source_id/);const catalog=readFileSync(new URL("../src/app/technical/developers/catalog.ts",import.meta.url),"utf8");assert.doesNotMatch(catalog,/create_broker_review_link/);});

test("privacy copy distinguishes minimization from anonymity and retained facts", () => { const source=readFileSync(new URL("../src/lib/copy.ts",import.meta.url),"utf8"); assert.match(source,/Privacy protection is automatic/); assert.match(source,/Necessary manufacturing facts/); assert.match(source,/cannot retroactively/); assert.doesNotMatch(source,/Cached predictions and precedent-check results are stored separately and are not removed by deleting the case/); });

test("uploaded draft reference travels outside the structured product", () => {
  const id = "src_" + "a".repeat(40);
  assert.equal(sourceReference({source_id:id}),id);
  assert.equal(sourceReference({source_id:"../../foreign"}),undefined);
  const product={name:"Draft",components:[]};
  const body={product};const out=withSourceReference(body,id);
  assert.equal(out.source_id,id);assert.equal(out.product,product);
  assert.equal(body.source_id,undefined);assert.equal(product.source_id,undefined);
  assert.deepEqual(withSourceReference(body,undefined),body);
});

test("retention copy separates privacy-linked derived caches from other retained caches and promises no data location", () => { const source=readFileSync(new URL("../src/lib/copy.ts",import.meta.url),"utf8"); assert.match(source,/Other cached predictions and precedent-check results, which are not linked to a check's privacy context/); assert.doesNotMatch(source,/purges the caches derived from that privacy context/); assert.match(source,/Deleting a check revokes privacy-context access\. Where cache purging is configured, linked cached files are deleted/); assert.match(source,/Readings held in server memory are not deleted at once: they become inaccessible and expire on their own within 24 hours, or when the server restarts/); assert.doesNotMatch(source,/The hosted deployment stores/); assert.match(source,/is intended to store cases and encrypted privacy maps/); });
