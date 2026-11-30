# Default-on product privacy implementation plan

> Approved implementation; execute task-by-task with engineering review, not an external legal/specialist gate.

**Goal:** Make automatic PII/identifier minimization the real product default, preserving necessary legal/manufacturing facts and normal workflows, with direct upload and opaque MCP references.
**Spec:** `docs/superpowers/specs/2026-11-29-default-on-product-privacy-design.md` (the user-approved design, copied before Task 1).
**Architecture:** Compile sanitized case-version projections before workflows; enforce final raw model/tool/MCP egress; seal reverse maps for authorized human views and case retention; prepare files locally before model exposure.
**Tech stack:** Existing Go/Next.js application, existing AEAD/envelope/blob/retention primitives, local detector/document preparation, existing approved model adapters.

## Global Constraints

- Privacy ON by default; no manual customer redaction or per-call approval popup; direct upload → opaque IDs → sanitized MCP outputs, no local connector.
- Preserve decision-critical legal/manufacturing facts; necessary confidential facts may reach the configured processor. No universal anonymity, compliance or detector-recall claim.
- Actual product/API/MCP coverage, not a demo-only endpoint. No silent raw fallback. Unsupported inputs fail safely and count as lost coverage, not success.
- Specialist/legal review is not a hackathon implementation or release gate. Real permissions, keys, security and truthful evidence still apply.
- User-edited PowerPoint and all pitch artifacts are out of scope. No unrelated feature work.
- No cloud LLM redactor or foundation-model fine-tuning. Experiments: LiteLLM gateway only, never Vertex. Never print/write credentials, gateway addresses or credential-file paths.
- $1,000 cumulative experiment ceiling; check ledger before future paid scoring, preregister/freeze first, retain every attempt/error/rejected variant. No paid call in Tasks 1–2.
- No deployment workflow/scripts/Terraform edits or unrelated owner infrastructure. The approved isolated backend Dockerfile/runtime OCR dependency is allowed, with non-root/resource safeguards and no new cloud resources.
- Active `eval-slice.yml` triggers Vertex on main changes in engine/router/clarify/verifier. Prefer verified constructor/blob adapter seams; do not weaken correctness. Resolve unavoidable trigger conflicts before merge, never silently change workflows or run forbidden experiments.
- No force-push/reset/stash/clean/branch deletion. Do not merge other people's branches or disturb another lane/lock.
- Commits, when made under the existing authorization: author and committer `Mizore66 <123628501+Mizore66@users.noreply.github.com>`, trailer `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. PR body ends `🤖 Generated with [Claude Code](https://claude.com/claude-code)`.
- Use Sonnet or the current session model; no Opus agents. Implementers must not spawn agents or their own reviewers.

### Task 1: Contract and preregistered feasibility fixtures

**Files:** revise old privacy spec/plan as superseded; new approved spec above; new `eval/privacy/README.md`, `protocol.json`, fixture/generator/validation tests and source manifest. Do not change runtime packages in this task.
**Consumes:** approved design, existing public source/evaluation conventions and current model/API boundary map.
**Produces:** validated, frozen-development/reserved data contract and truthful automatic/default-on scope. No model results, detector results or activated feature claim.

- [ ] Replace the old manual opt-in/single-turn execution contract with the approved default-on product-wide scope, preserving the historical docs as clearly superseded rather than deleting them.
- [ ] Define detection classes, preserved legal fields, caller/recipient purposes, case-version map versus short operation lease lifecycle, fail-closed outcomes and human-versus-model output channels. Pinned cases do not create a client-selectable exemption.
- [ ] Write fixture/protocol validation tests first and demonstrate a meaningful failing validation before implementing the generator/validator. Validate independent planted spans, hashes/splits/counts, legal-field preservation expectations, malformed metadata and no invented model results.
- [ ] Build at least 400 reserved transport/PII challenge fixtures and separate development cases, plus at least 200 reserved source-grounded utility cases distinct from development. Use existing public/source-grounded legal examples and explicitly fictitious identities only; do not read private documents, secrets or unrelated projects. Avoid claiming dependent variations are independent rulings.
- [ ] Freeze three comparison modes (original; automatic identity tokenization; stronger fact minimization), three paired repeats, zero-known-escape versus detector-recall metrics, zero new unsafe confident decisions and observed 2pp agreement/coverage margin. Include blocks/errors, latency/cost, media and MCP-specific receipts; no population guarantee.
- [ ] Record actual source paths/hashes/selection and authoring limits. Hash/freeze before any model scoring; changing the protocol invalidates scored results. No model calls or environment/credential helpers in this task.
- [ ] Run only targeted offline validation tests; write task report with changes, actual commands/output, red/green evidence, hash/count summary and concerns. Do not push, merge or deploy.

### Task 2: Automatic compiler and sealed context lifecycle

**Files:** new `backend/internal/confidential/` core and tests; dependency/license manifest only after vetted local feasibility; reuse existing `envelope`, `blob`, retention contracts.
**Consumes:** Task 1 field/fixture protocol.
**Produces:** trusted policy/scope, automatic detector, typed projection, random opaque token vocabulary, sealed persistent case-version contexts and expiring operation leases.

- [ ] Test-first policy identity isolation, legal-field preservation, automatic detector classes, escaped/Unicode input, token forgery, concurrency, source mutation, deletion/rotation and retention.
- [ ] Implement the smallest real local detector/compiler, using structured/entity fields plus measured local recognition, never a cloud-model redactor or universal-detection assertion.
- [ ] Bind sealed maps to tenant/case/source/policy and keep their lifecycle separate from operation leases. Human-only restoration must not become an internal model/tool response.
- [ ] Run reserved deterministic transport tests only after the development candidate is frozen; report misses and coverage honestly. Review before integration.

### Task 3: Raw-send enforcement and scoped caches

**Files:** new confidential guard/cache adapters; `backend/cmd/server/main.go`, `japan.go`; safe config/error/health wiring and tests. Prefer no watched-directory edits.
**Consumes:** Task 2 scopes/compiler/contexts.
**Produces:** all raw Generate and Embed attempts gated, purpose-bound server callers, encrypted tenant/context/policy/version cache storage.

- [ ] Test unknown/spoofed scopes and every text/schema/argument/Parts field; preserve trusted tool protocol IDs/signatures with provenance, votes, retries/fallback and metering-off behavior.
- [ ] Install guard below every raw provider wrapper, including separately constructed fallback/Japan clients; no raw fallback on privacy error.
- [ ] Namespace `blob.Store` Get/Put before engine/verifier cache hits; explicitly cover in-memory scope/near-miss/advice caches, plan flights, idempotency and SSE. Old raw entries never satisfy new reads.
- [ ] Add AST constructor/caller allowlist proof patterned after logsafe; constant system probes are explicit and not request-controlled.

### Task 4: Product workflow projections and safe public tools

**Files:** `backend/internal/httpapi/{principal,cases,stream,...}.go`, `caseagent`, extraction/other caller adapters, scoped state and integration tests.
**Consumes:** guarded models and context services.
**Produces:** sanitized input/output state throughout origin, specialist/rule, planning/verifier, chat/what-if, scope-reader and related workflows.

- [ ] Create trusted scope after existing principal verification independently of usage metering; compile before workflows/cache reads.
- [ ] Keep tokens across nested ADK/tool/what-if/vote operations; do not restore shared model responses. Gate final tool requests and arguments.
- [ ] Form CROSS requests from a public-field allowlist or use local public retrieval; do not send arbitrary private queries.
- [ ] Migrate/compile authorized legacy cases safely; source/policy changes, deletion and stale async outputs cannot reopen raw paths.

### Task 5: Local file preparation before model inference

**Files:** media/document preparation, extract adapter, backend Dockerfile dependency stage and tests; no workflow/Terraform changes.
**Consumes:** detector and transport guard.
**Produces:** supported text/CSV/XLSX and measured printed-image/PDF OCR paths that send only sanitized text/layout, never original pixels/PDF.

- [ ] Test current media limits, metadata/hidden layers, malformed/oversized documents, OCR missingness/low confidence and temp-file cleanup before adding preparation code.
- [ ] Reuse current parsers/limits; add vetted pinned local PDF renderer/OCR with bounded execution/output and non-root runtime.
- [ ] Preserve legal facts/row associations or explicitly refuse unreadable/unsupported inputs; no raw fallback. Do not present intermediate image blocking as finished support.
- [ ] Verify the actual container and final outgoing payloads and measure OCR/utility separately from text preparation.

### Task 6: Direct upload, MCP-safe views and human display

**Files:** HTTP source/reference routes and serializers; `mcpserver/{server,tools,media,answers,...}`; minimal frontend upload/API/status/privacy/docs integration.
**Consumes:** compiled case/source contexts.
**Produces:** normal upload → authenticated opaque IDs; sanitized MCP/API model-facing output; separate verified human re-identification.

- [ ] Test BOTH text and structured outputs/errors across every tool, nested fields, exports, lists and review flows; new serializers fail safe.
- [ ] Preserve MCP `isolated(ctx)` principal reconstruction; trusted audience metadata conveys no outer privileges and no header can authorize a raw view.
- [ ] IDs do not grant access; verify principal/case role on lookup. Model responses never carry an original-file/human-export credential.
- [ ] Replace base64-through-chat media intake with uploaded source IDs. Keep UI automatic, with status/limitations and safe errors, no manual scrubber or per-call consent popup.

### Task 7: Paired utility evidence, hardening and delivery

**Files:** evaluation harness/results summaries, focused regressions, data-handling/roadmap/claims, no deck edits.
**Consumes:** integrated candidate and frozen protocol.
**Produces:** truthful tested/built/deployed status and final reviewed product feature.

- [ ] Check budget; use approved gateway only for preregistered public/synthetic paired scoring; record all outcomes and rejected candidates. No silent protocol/test relabelling.
- [ ] Run privacy corpus, utility/coverage/unsafe-accept gates, media and latency checks; investigate failures rather than calling blocks correct.
- [ ] Run Go race/unit/vet/claims checks, frontend tests/lint/build, actual container/app and MCP upload/reference/plan/chat/human-view smoke tests.
- [ ] Independent engineering whole-branch review; correct exact-head CI; check watched-path diff/provider automation before authorized push/merge; no unrelated branches or locks.
- [ ] Dedicated real key and recipient configuration are actual activation dependencies, not specialist-review requirements. Test with isolated keys; never substitute unrelated secrets. Verify deployed revision/live protected behavior before claiming deployed; update issue #999 and roadmap accurately.

## User-approved document-first extension (30 November 2026)

Execute Tasks 8–10 now under the user's explicit instruction to proceed with XLSX/PDF file formats. They extend the existing approved intake, not another backend feature or a replacement study. Task 7's prior failed narrative qualification remains failed. Read the document-first extension in the Spec. Keep the existing plan workspace and one source writer at a time.

Additional constraints: no new dependency/model/runtime; no paid call or Reserved access in Tasks 8–10; no local container/engine/VM/global-cache operation. Every local Go invocation explicitly sets `UNDE_SKIP_CONTAINER_TEST=1 UNDE_CONTAINER_ENGINE=/usr/bin/false GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOENV=off GOFLAGS='' GOWORK=off`. Retain full stdout/stderr and EXIT_STATUS. Source upload remains authenticated and opaque-reference based. The historical eval-slice trigger note above is superseded by the owner's current manual-only workflow; never invoke or modify it.

### Task 8: Bounded visible-sheet reader and structure-preserving local preparation

**Files:** create `backend/internal/bom/sheets.go`, `sheets_test.go`, `backend/internal/extract/sheets.go`, `sheets_test.go`; modify `backend/internal/bom/bom.go` only for shared internals/legacy compatibility and `backend/internal/extract/source.go` for preparation dispatch.

**Interfaces:** add `bom.ReadSheets(ctx context.Context, r io.Reader) ([]Sheet, error)` with `type CellRange struct { FirstRow, FirstCol, LastRow, LastCol int }` and `type Sheet struct { Title string; Rows [][]string; RowNumbers, Columns []int; Merges []CellRange }`. Positions/ranges are original 1-based coordinates, while Rows contains only aligned visible cells. Title is the visible sheet tab name kept locally for classification (it can carry meaning such as a country); it is never put in errors, logs or metadata and is never sent unsanitized. Existing `ReadRows(io.Reader) ([][]string,error)` remains first-visible-sheet compatible. Add local `extract.prepareSheets(ctx context.Context, sheets []bom.Sheet, file int) (media.Prepared,error)`; existing `Extractor.PrepareMedia(ctx,[]File)` dispatches sheets locally and retains OCR for image/PDF. Keep the renderer in extract (imports both bom and media); do not introduce a media→bom import cycle.

- [ ] Add actual Excelize-built workbook and CSV tests before implementation. This core assertion must initially fail because ReadSheets is absent:

```go
f := excelize.NewFile()
_ = f.SetCellValue("Sheet1", "A1", "Manufacturing summary")
_, _ = f.NewSheet("Components")
_ = f.SetSheetRow("Components", "A1", &[]any{"Material", "Country", "Supplier"})
_ = f.SetSheetRow("Components", "A2", &[]any{"Water Treatment", "Vietnam", "Example Supplier 473 Ltd"})
b, err := f.WriteToBuffer()
if err != nil { t.Fatal(err) }
sheets, err := ReadSheets(context.Background(), bytes.NewReader(b.Bytes()))
if err != nil || len(sheets) != 2 { t.Fatalf("visible sheets: %v, %v", sheets, err) }
if got := sheets[1].Rows[1][0]; got != "Water Treatment" { t.Fatalf("lost fact: %q", got) }
```

- [ ] Cover first-sheet compatibility, title rows, merged headers without duplicated merged data, two visible sheets, hidden sheet/row/column exclusion, unknown visible columns, blanks versus zero, cached formula values without formula execution/text, comments/properties/defined names/external links excluded, truncated/oversized/zip-bomb/wide/tall/canceled inputs. Filenames never enter Prepared.Text; a visible sheet title appears only as a scoped caption that the normal privacy compiler must sanitize like other visible text (Task 9 proves private-title redaction versus country-title preservation at the wire).
- [ ] Implement bounded reading: 5 MiB file bytes (detect excess, never silently truncate), existing 32 MiB unzip/16 MiB XML/64 columns/2,000 bytes per cell. New-source aggregate per workbook: at most 10 visible sheets, 64 total sheet entries, 1,000 scanned rows, 64,000 cells and 400,000 prepared-text bytes. Refuse excess with value-free errors. Check cancellation while scanning. The old importer does not start rejecting or consuming later sheets.
- [ ] Render explicit file/sheet boundaries and aligned rows/cells, retaining all visible columns and missingness. Reuse OCR dialect where safe. Add delimiter/newline/marker-in-cell adversarial tests; never allow cell content to forge a row, header or private-column assignment. Use a small shared codec/parser only if necessary, not silent character/data deletion. Keep mixed-file indices stable and total source page/sheet units bounded at 10.
- [ ] Pure spreadsheet preparation works without the OCR runtime; image/PDF preparation still requires its existing local runtime. No raw sheet bytes can reach model media. Run focused bom/extract tests and vet with all safety flags; commit explicit own files and report APIs/RED/GREEN/limits, then stop for independent review.

### Task 9: Actual upload, contextual role classification and source round-trip

**Files:** `backend/internal/httpapi/media.go`, `privacy_sources.go`, new `privacy_source_files_test.go`; `backend/internal/confidential/roles.go` and focused file-role tests only as observed failures require; `backend/internal/media/mediatest/fixtures.go` and actual OCR tests; relevant frontend upload accept/validation and concise docs/tests. Read frontend/AGENTS.md and applicable installed Next guides before frontend changes.

**Interfaces:** new internal `readSourceFiles(w http.ResponseWriter,r *http.Request) ([]extract.File,string,string,error)` accepts checked CSV/XLSX plus existing image/PDF for /v1/sources. Keep legacy readMedia/image extraction behavior unchanged. Use Task 8's existing PrepareMedia signature and existing sealed facts/source_id lifecycle, not a caller-selected exemption or raw export.

- [ ] First add a multipart **real XLSX** upload regression and a **real generated PDF with party column** regression, not simulatedOCR strings. Upload as an authorized principal, reopen/reuse the returned source_id, extract/predict against a recording model, inspect both MCP channels and the final guarded provider request. Wrong principal/foreign token cannot gain access.
- [ ] Assert private Supplier/Contact cells become owned tokens; material/process/country/HTS+edition/quantity/unit/order/blanks survive. Add a private person/email inside a manufacturing or Notes cell: that content must still be minimized. Test the same technical words in a private party column versus a manufacturing description without granting a blanket public-cell exemption.
- [ ] Support title/merged/repeated headers and unknown visible columns using actual structure. A data row cannot become a header and clear a known private-column role. Improve local NER context/role handling only from observed real-file failures; do not disable PERSON/ORG, add fixture-ID exemptions or merely rename an allowlist. Unknown/ambiguous content still undergoes safe detection.
- [ ] Verify preparation is stable across first compile → sealed save → sourceBody → rebase → final per-send Prepare. Compare preserved facts and party-token identity, not random nonce bytes across unrelated contexts. If in-band structure cannot survive, add minimal server-derived sealed layout provenance with tests; never trust a body/header layout flag as an egress bypass.
- [ ] Source sniffing checks content, not filename/Content-Type claims; arbitrary ZIP/docx/macro-enabled workbooks and malformed CSV fail closed. Require a real multi-column CSV record, while allowing title/blank rows and quoted multiline cells. Keep 4 files/8 MiB total and spreadsheet 5 MiB per file; apply all aggregate limits. Widen only actual source-upload UI accepted formats and truthful limits, no unrelated redesign.
- [ ] Run focused real-file/native-OCR, compiler/guard/MCP and frontend checks; use existing CI for Linux image validation. Commit/report measured capabilities and unresolved formats; no claim that file support resolves prior model-confidence safety failures. Independent review before next task.

### Task 10: Separate reproducible file-input cohort and offline report

**Files:** new `eval/privacy/document-input-v1/` manifest/labels/README plus actual file fixtures or deterministic generators; focused `backend/internal/httpapi/privacy_document_cohort_test.go` using actual source upload and recording model. No edits to prior frozen fixtures/protocol/results.

- [ ] Freeze a separate synthetic-document cohort: title+merged-header XLSX, multi-sheet XLSX, unknown-column/multiline CSV, repeated-header PDF and party-column PDF, with private canaries in identity and manufacturing cells and independently specified vital facts. Generate/open actual .xlsx/.csv/.pdf bytes; never substitute JSON facts for the input. Mark fixtures synthetic, not customer evidence.
- [ ] Manifest binds case ID, file format, actual file SHA256, generator/version if used, expected private spans/roles and preserved country/process/code/value/unit/order/missingness. JSON/JSONL is only metadata/results. If binary generation is not byte-stable, retain exact generated inputs/hashes and do not claim determinism.
- [ ] Drive actual authenticated multipart upload → source ID → reuse/extract/predict → provider capture and MCP views for every fixture. Report unsupported/refused/missing/altered/leaked outcomes explicitly, including zero-call refusals. Raw binary/metadata/private canaries must not reach external-model parts, public outputs or error/log channels.
- [ ] Produce a private offline engineering report: per-format coverage, detection misses/false redactions and fact loss, processing latency and native OCR/tool versions. No model-accuracy or live-study result invented from a fake model. Any later paid utility study needs a prospective source-bound file-input design and existing budget authority; never relabel historical narrative failures.
- [ ] Independent engineering review; exact-head CI; retain draft/unreleased status until actual release evidence supports it. PowerPoint and custom-template roadmap handoff remain untouched.
