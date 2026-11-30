import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { filterTools, rates, toolGroups, tools } from "../src/app/technical/developers/catalog.ts";
import { apiBase, endpoints, fieldInfo, keyHeader, mcpEndpoint, restExample, setupExamples, toolExamples } from "../src/app/technical/developers/examples.ts";
import { endpointId, restEndpoints, restGroups } from "../src/app/technical/developers/rest.ts";

const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");
const dir = "../src/app/technical/developers/";
const pages = ["page.tsx", "quickstart.tsx", "mcp/page.tsx", "mcp/setup.tsx", "tools/page.tsx", "tools/picker.tsx", "rest/page.tsx", "rest/picker.tsx", "dev-bar.tsx", "dev-ui.tsx"]
  .map((p) => read(dir + p))
  .join("\n");
const mcp = read("../../docs/MCP.md");
const openapi = read("../../docs/api/openapi.yaml");
const documented = [...mcp.matchAll(/^\| `([a-z_]+)` \| `[A-Z]+ [^`]+`[^|]*\| ([^|]+) \|/gm)].map(([, name, cls]) => [name, cls.trim()]);

test("the tool picker covers every documented tool, in plain words, with an example", () => {
  const classes = { basic: "basic", light: "light", heavy: "heavy", lookup: "ruling lookup" };
  assert.ok(documented.length >= 21);
  assert.deepEqual(new Set(tools.map((t) => t.name)), new Set(documented.map(([name]) => name)));
  assert.deepEqual(new Set(Object.keys(toolExamples)), new Set(tools.map((t) => t.name)));
  const docsByName = Object.fromEntries(documented);
  for (const t of tools) {
    assert.ok(docsByName[t.name].startsWith(classes[t.rate]), t.name);
    assert.ok(toolGroups[t.group], t.name);
    assert.ok(t.summary.endsWith(".") && t.useWhen.endsWith("."), t.name);
    // The REST route named on the tool is the one docs/MCP.md gives.
    const [method, path] = t.rest.split(" ");
    // Protected media extraction runs the source route; the docs table keeps the legacy multipart row.
    if (t.name !== "extract_product_from_media") assert.ok(mcp.includes(`| \`${t.name}\` | \`${method} ${path}`), t.name);
    for (const n of t.next ?? []) assert.ok(tools.some((o) => o.name === n), `${t.name} → ${n}`);
    for (const f of t.required ?? []) assert.ok(fieldInfo[f], `${t.name}.${f}`);
    assert.equal(typeof toolExamples[t.name].input, "object", t.name);
    assert.ok(Object.keys(toolExamples[t.name].output).length, t.name);
  }
  assert.ok(toolExamples.plan_production_moves.input.target_country);
  assert.ok(!("plan_production_move" in toolExamples));
});

test("tool search matches the name, the plain description and the group", () => {
  assert.equal(filterTools("").length, tools.length);
  assert.deepEqual(filterTools("  PREDICT origin  ").map((t) => t.name), ["predict_origin"]);
  assert.deepEqual(filterTools("broker decided").map((t) => t.name), ["get_broker_review_status"]);
  assert.deepEqual(filterTools("predict_origin", "tariff"), []);
});

test("MCP setup follows docs/MCP.md, with and without a key", () => {
  assert.equal(mcpEndpoint, "https://undelabs.dev/mcp");
  assert.ok(mcp.includes(setupExamples.gemini.code), "keyed Gemini command");
  assert.match(setupExamples.gemini.code, /Authorization: Bearer op_/);
  assert.ok(mcp.includes(setupExamples.claudeCode.code), "keyed Claude Code command");
  const relay = JSON.parse(setupExamples.claude.code).mcpServers.unde;
  assert.equal(relay.command, "npx");
  assert.deepEqual(relay.args, ["-y", "@undelabs/mcp"]);
  assert.equal(relay.env.UNDE_API_KEY, "op_...");
  assert.match(mcp, /npx -y @undelabs\/mcp/);
  assert.match(setupExamples.adk.code, /StreamableHTTPConnectionParams/);
  assert.match(setupExamples.adk.code, /Authorization": "Bearer op_/);
  assert.match(setupExamples.adk.code, /sse_read_timeout=900/);
  assert.match(mcp, /sse_read_timeout=900/);
  assert.match(setupExamples.adk.note, /Agent Development Kit \(ADK\)/);
  for (const setup of Object.values(setupExamples)) assert.ok(!("anonymous" in setup));
});

test("every REST endpoint is in OpenAPI, grouped, and builds a request", () => {
  assert.equal(keyHeader, "X-API-Key: op_...");
  assert.equal(apiBase, "https://undelabs.dev/api");
  const ids = new Set();
  for (const e of restEndpoints) {
    assert.ok(openapi.includes(`\n  ${e.path}:\n`), e.path);
    const block = openapi.slice(openapi.indexOf(`\n  ${e.path}:\n`), openapi.indexOf("\n  /", openapi.indexOf(`\n  ${e.path}:\n`) + 4));
    assert.match(block, new RegExp(`\\n    ${e.method.toLowerCase()}:`), `${e.method} ${e.path}`);
    assert.ok(restGroups.includes(e.group), e.path);
    assert.ok(rates[e.rate], e.path);
    assert.ok(e.summary.endsWith("."), e.path);
    ids.add(endpointId(e));
    const ex = restExample(e);
    assert.ok(ex.command.startsWith(`curl -X ${e.method} "${apiBase}/v1/`), e.path);
    assert.equal(ex.command.includes(keyHeader), e.needsKey !== false, e.path);
    assert.ok(!ex.command.includes("case_access_key"), e.path);
    if (ex.output) assert.ok(!("case_access_key" in ex.output), e.path);
    for (const f of Object.keys(ex.body ?? {})) assert.ok(fieldInfo[f], `${e.path}.${f}`);
  }
  assert.equal(ids.size, restEndpoints.length, "endpoint ids are unique");
  assert.equal(restExample(restEndpoints[0]).status, "201");
  assert.match(restExample(restEndpoints.find((e) => e.path === "/v1/rulings")).command, /\?q=heat\+gun/);
});

test("examples read calibrated confidence and say they are not rulings", () => {
  assert.equal(endpoints.predict.output.prediction.calibrated_confidence, 0.96);
  assert.match(endpoints.predict.output.disclaimer, /^Not a ruling\./);
  assert.match(pages, /Use this, not <code>confidence<\/code>/);
  assert.match(pages, /Local examples only/);
  assert.match(pages, /not an official ruling/);
});

test("the pages send no real calls and keep internal terms off the page", () => {
  assert.doesNotMatch(pages, /\bfetch\s*\(|XMLHttpRequest/);
  assert.doesNotMatch(pages, /LiteLLM|\bD\d{2,3}\b|op_visitor|X-Visitor-ID|HttpOnly/);
  assert.match(openapi, /^openapi: 3\.1\./);
});

test("the Developers dropdown lists the four sections, grouped, plus the references", () => {
  const bar = read(dir + "dev-bar.tsx");
  for (const t of ["Quickstart", "MCP server", "REST API", "Pick a tool", "Full API reference", "Limits and error codes"]) assert.ok(bar.includes(`title: "${t}"`), t);
  assert.match(bar, /const groups = \["Get started", "Connect", "Reference"\]/);
  assert.match(bar, /aria-expanded=\{open\}/);
  assert.match(bar, /e\.key !== "Escape"/);
  // Old #hash links land on the split pages.
  const quick = read(dir + "quickstart.tsx");
  for (const h of ["#mcp", "#api", "#tool-heading"]) assert.ok(quick.includes(`"${h}"`), h);
});

test("protected MCP examples use authenticated references without human capabilities", () => {
  const media = toolExamples.extract_product_from_media;
  assert.deepEqual(Object.keys(media.input), ["source_id"]);
  assert.match(media.input.source_id, /^src_[a-f0-9]{40}$/);
  assert.equal(toolExamples.create_broker_review_link, undefined);
  for (const [name, example] of Object.entries(toolExamples)) {
    assert.ok(!JSON.stringify(example).includes("case_access_key"), name);
    assert.ok(!JSON.stringify(example.input).includes("mime_type"), name);
  }
  assert.match(toolExamples.predict_origin.note, /API key/);
  assert.match(toolExamples.predict_origin.note, /source_id/);
  assert.ok(!("case_access_key" in fieldInfo) && !pages.includes("case_access_key"));
  assert.ok(!tools.some((t) => t.name === "create_broker_review_link" || t.required?.includes("files")));
  for (const { command, output } of Object.values(endpoints)) {
    assert.ok(!command.includes("case_access_key") && !("case_access_key" in output));
  }
});

test("source-ID media extraction shows the source route with the ID in the path and no body", () => {
  const tool = tools.find((t) => t.name === "extract_product_from_media");
  assert.equal(tool.rest, "POST /v1/sources/{source}/extract");
  assert.ok(openapi.includes("\n  /v1/sources/{source}/extract:\n"));
  assert.ok(!restEndpoints.some((e) => e.path === "/v1/products/extract-media"));
  const e = restEndpoints.find((x) => x.tool === "extract_product_from_media");
  assert.equal(e.method, "POST");
  assert.equal(e.path, "/v1/sources/{source}/extract");
  const ex = restExample(e);
  assert.match(ex.command, /^curl -X POST "https:\/\/undelabs\.dev\/api\/v1\/sources\/src_[a-f0-9]{40}\/extract"/);
  assert.ok(ex.command.includes(keyHeader));
  assert.ok(!ex.command.includes("source_id") && !ex.command.includes("{source}") && !ex.command.includes("-d "));
  assert.deepEqual(ex.body ?? {}, {});
  assert.ok(!ex.command.includes("extract-media") && !ex.command.includes("multipart"));
});
