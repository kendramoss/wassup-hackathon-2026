import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

// Real api client and real draftFromFiles against a stubbed fetch: these tests
// check the requests the browser code makes (URL, method, body, headers, call
// order, what a failure stops). They do not drive a browser.
const { api, ApiError } = await import("../src/lib/api/client.ts");
const { draftFromFiles } = await import("../src/lib/source-upload.ts");
const { routeFor, MEDIA_MAX_BYTES, SPREADSHEET_MAX_BYTES } = await import("../src/lib/media-upload.ts");

const SRC = "src_" + "a".repeat(40);
const DRAFT = "src_" + "b".repeat(40);
const json = (status, body) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
const draftBody = (extra = {}) => ({ product: { name: "Heat gun", components: [], operations: [] }, warnings: [], ...extra });

async function withFetch(handler, run) {
  const real = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (url, init = {}) => {
    calls.push({ url: String(url), method: init.method, headers: init.headers, body: init.body, signal: init.signal });
    return handler(calls[calls.length - 1], calls.length);
  };
  try {
    return await run(calls);
  } finally {
    globalThis.fetch = real;
  }
}
const f = (name, type, size = 10, text = "x") => {
  const file = new File([text], name, { type });
  return size === 10 ? file : Object.defineProperty(file, "size", { value: size });
};
const ok = (c, n) => (n === 1 ? json(201, { source_id: SRC, expires_at: "2026-11-30T12:30:00Z" }) : json(200, draftBody({ source_id: DRAFT, expires_at: "2026-11-30T12:30:00Z" })));

test("mixed CSV, XLSX, PDF and image: one multipart upload, then the extract, nothing else", () =>
  withFetch(ok, async (calls) => {
    const files = [f("a.csv", "text/csv"), f("b.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"), f("c.pdf", "application/pdf"), f("d.png", "image/png")];
    const d = await draftFromFiles(files, { name: "Heat gun", family: "motorised_tools_small_appliances" });
    assert.deepEqual(calls.map((c) => [c.method, c.url]), [["POST", "/api/v1/sources"], ["POST", `/api/v1/sources/${SRC}/extract`]]);
    const form = calls[0].body;
    assert.ok(form instanceof FormData);
    assert.equal(form.getAll("file").length, 4);
    assert.equal(form.get("name"), "Heat gun");
    assert.equal(form.get("family"), "motorised_tools_small_appliances");
    assert.deepEqual([...form.keys()].filter((k) => !["file", "name", "family"].includes(k)), []);
    // the browser, not the code, sets the multipart boundary header
    assert.equal(calls[0].headers?.["Content-Type"] ?? calls[0].headers?.["content-type"], undefined);
    assert.equal(calls[1].headers["Content-Type"], "application/json");
    assert.equal(calls[1].body, "{}");
    assert.equal(d.source_id, DRAFT, "the draft's own reference is the one kept");
  }));

test("file names are not sent: not as the product name, not as the multipart filename", () =>
  withFetch(ok, async (calls) => {
    await draftFromFiles([f("Acme-secret-supplier-BOM.xlsx", "")], {});
    const form = calls[0].body;
    assert.equal(form.has("name"), false);
    assert.equal(form.has("fallback_name"), false);
    assert.equal(form.has("name_hint"), false);
    assert.doesNotMatch(form.get("file").name, /Acme|secret|xlsx/);
  }));

test("no credential is added by the page: no Authorization, no API key header", () =>
  withFetch(ok, async (calls) => {
    await draftFromFiles([f("a.csv", "text/csv")], {});
    for (const c of calls) assert.deepEqual(Object.keys(c.headers ?? {}).filter((h) => /authorization|api-key|token|cookie/i.test(h)), []);
  }));

test("the extract reference stands in only when the draft carries none", () =>
  withFetch((c, n) => (n === 1 ? ok(c, 1) : json(200, draftBody())), async () => {
    const d = await draftFromFiles([f("a.csv", "text/csv")], {});
    assert.equal(d.source_id, SRC);
    assert.equal(d.expires_at, "2026-11-30T12:30:00Z");
  }));

for (const [status, code] of [[401, "unauthenticated"], [413, "invalid_input"], [415, "invalid_input"], [422, "invalid_input"], [503, "internal"]]) {
  test(`upload ${status}: the error reaches the caller, no extract and no legacy request is sent`, () =>
    withFetch(() => json(status, { code, message: `refused ${status}` }), async (calls) => {
      await assert.rejects(draftFromFiles([f("a.csv", "text/csv")], {}), (e) => e instanceof ApiError && e.status === status);
      assert.deepEqual(calls.map((c) => c.url), ["/api/v1/sources"]);
    }));
}

for (const status of [403, 422, 503]) {
  test(`extract ${status}: the error reaches the caller and no legacy importer is tried`, () =>
    withFetch((c, n) => (n === 1 ? ok(c, 1) : json(status, { code: "invalid_input", message: `refused ${status}` })), async (calls) => {
      await assert.rejects(draftFromFiles([f("a.csv", "text/csv")], {}), (e) => e instanceof ApiError && e.status === status);
      assert.deepEqual(calls.map((c) => c.url), ["/api/v1/sources", `/api/v1/sources/${SRC}/extract`]);
      assert.equal(calls.some((c) => /products\//.test(c.url)), false);
    }));
}

test("a reference that is not a source ID is refused before the extract", () =>
  withFetch(() => json(201, { source_id: "../../products/import", expires_at: "x" }), async (calls) => {
    await assert.rejects(draftFromFiles([f("a.csv", "text/csv")], {}), /usable reference/);
    assert.equal(calls.length, 1);
  }));

test("an extract with no product is an error, not an empty draft", () =>
  withFetch((c, n) => (n === 1 ? ok(c, 1) : json(200, { warnings: [] })), async () => {
    await assert.rejects(draftFromFiles([f("a.csv", "text/csv")], {}), /No readable product/);
  }));

test("abort: the signal reaches both requests and an aborted upload stops before the extract", () => {
  const ctl = new AbortController();
  return withFetch(
    (c) => {
      ctl.abort();
      throw new DOMException("aborted", "AbortError");
    },
    async (calls) => {
      await assert.rejects(draftFromFiles([f("a.csv", "text/csv")], { signal: ctl.signal }), (e) => e.name === "AbortError");
      assert.equal(calls.length, 1);
      assert.equal(calls[0].signal, ctl.signal);
    },
  );
});

test("the signal is passed to the extract request too", () => {
  const ctl = new AbortController();
  return withFetch(ok, async (calls) => {
    await draftFromFiles([f("a.csv", "text/csv")], { signal: ctl.signal });
    assert.equal(calls[1].signal, ctl.signal);
  });
});

test("the old JSON uploadSource still posts JSON for programmatic product or facts", () =>
  withFetch(() => json(201, { source_id: SRC, expires_at: "2026-11-30T12:30:00Z" }), async (calls) => {
    await api.uploadSource({ facts: "x" });
    assert.equal(calls[0].url, "/api/v1/sources");
    assert.equal(calls[0].headers["Content-Type"], "application/json");
  }));

// ---- limits the page states before it uploads ---------------------------
const g = (name, type = "", size = 1000) => ({ name, type, size });
test("any mix of supported files is one source upload", () => {
  assert.deepEqual(routeFor([g("a.csv"), g("b.xlsx"), g("c.pdf", "application/pdf"), g("d.png", "image/png")]), { route: "source" });
  assert.deepEqual(routeFor([g("only.xlsx")]), { route: "source" });
});
test("more than four files is refused", () => assert.match(routeFor([1, 2, 3, 4, 5].map((i) => g(`p${i}.csv`))).error, /at most 4/));
test("a spreadsheet over 5 MiB is refused, a PDF of that size is not", () => {
  assert.equal(routeFor([g("a.xlsx", "", SPREADSHEET_MAX_BYTES)]).route, "source");
  assert.match(routeFor([g("a.xlsx", "", SPREADSHEET_MAX_BYTES + 1)]).error, /at most 5 MB/);
  assert.match(routeFor([g("a.csv", "text/csv", SPREADSHEET_MAX_BYTES + 1)]).error, /at most 5 MB/);
  assert.equal(routeFor([g("a.pdf", "application/pdf", SPREADSHEET_MAX_BYTES + 1)]).route, "source");
  assert.ok(MEDIA_MAX_BYTES > SPREADSHEET_MAX_BYTES);
});
test("macro-enabled, older and non-document names are refused with a clear message", () => {
  for (const n of ["m.xlsm", "o.xls", "b.xlsb", "d.docx", "x.gif", "p.heic"]) assert.match(routeFor([g(n)]).error, /CSV, Excel \(\.xlsx\), PDF/);
});
test("a name the page cannot judge is left to the server, which reads the bytes", () => assert.equal(routeFor([g("export")]).route, "source"));

// ---- the real /api proxy forwards the multipart upload unchanged ----------
test("the proxy forwards a multipart /sources upload: content type, body bytes, path, and the signed-in identity", async () => {
  process.env.BACKEND_URL = "http://backend.test";
  delete process.env.K_SERVICE;
  const { proxyBackend } = await import("../src/lib/backend.ts");
  const real = globalThis.fetch;
  let seen;
  globalThis.fetch = async (url, init = {}) => {
    if (!String(url).startsWith("http://backend.test")) return real(url, init);
    seen = { u: String(url), method: init.method, headers: Object.fromEntries(new Headers(init.headers)), body: init.body };
    return json(201, { source_id: SRC, expires_at: "2026-11-30T12:30:00Z" });
  };
  try {
    const form = new FormData();
    form.append("file", new File(["a,b\n1,2"], "upload-1", { type: "text/csv" }));
    form.append("name", "Heat gun");
    const req = new Request("http://front.test/api/v1/sources", { method: "POST", body: form, headers: { cookie: "op_user=aaa.bbb.ccc; op_visitor=v1" } });
    const sentType = req.headers.get("content-type");
    const res = await proxyBackend(req, "sources");
    assert.equal(res.status, 201);
    assert.equal(seen.u, "http://backend.test/v1/sources");
    assert.equal(seen.method, "POST");
    assert.match(seen.headers["content-type"], /^multipart\/form-data; boundary=/);
    assert.equal(seen.headers["content-type"], sentType);
    assert.equal(seen.headers["x-user-token"], "aaa.bbb.ccc");
    const text = new TextDecoder().decode(seen.body);
    assert.match(text, /name="file"/);
    assert.match(text, /a,b\n1,2/);
    assert.match(text, /Heat gun/);
  } finally {
    globalThis.fetch = real;
  }
});
