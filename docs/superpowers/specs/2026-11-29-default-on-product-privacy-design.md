# Default-on automatic product privacy — approved design

**Status: approved design; implementation and activation not yet complete.** This supersedes the reviewed-text-only proposal of 28 November.

## Context and confirmed scope

Build privacy into the **actual product**, not a demo-only endpoint. The user chose **on by default** and **direct application upload → opaque case/file IDs → sanitized MCP results**. No customer manual redaction, local connector, or approval popup on every inference. This supersedes the older manually reviewed, single-turn privacy proposal in issue #999.

Automatically minimize unnecessary PII and company identifiers while preserving decision-critical countries, production steps, material transformations, tariff codes/editions, values/denominators and missingness. Necessary manufacturing facts may still reach the configured processor; say so clearly. Do not claim universal anonymity or legal certification. Outside legal/domain review is NOT a hackathon blocker. The user's edited PowerPoint is untouched.

## Document-first extension approved 30 November 2026

The audience supplies XLSX, CSV, PDF and existing supported image documents. The user approved extending actual intake and evaluation to those file formats after the text-centric validation gap was identified. File inputs must be real binaries, not strings merely labelled spreadsheet or OCR; JSON/JSONL remains acceptable for labels, manifests and result receipts.

Reuse the bounded Excelize BOM reader and local OCR, not a new model, Python service or document platform. Preserve all visible worksheet rows/columns and meaningful table/header/merged-header boundaries through local classification and sealed-source/send round trips. Unknown visible columns cannot be silently discarded. Keep legacy first-sheet BOM import behavior through its existing API. Source upload additionally accepts bounded XLSX/CSV; existing direct image/PDF extraction contracts do not start forwarding spreadsheets as model media.

Use field/column/section context to recognize private supplier/customer/contact values and manufacturing country, material, process, code, quantity, unit and missingness. Formatting is evidence, never a blanket PII exemption. A name, email, identifier or private inventory match inside a manufacturing cell remains protected. Preserve strong role/suffix/inventory precedence and per-send checking. Reuse the existing OCR row/column dialect where it safely represents cells; prevent literal cell delimiters, newlines or marker strings from forging structure. If a small shared codec/parser extension is necessary, test normalized offsets and round-trip fidelity, never silently discard or alter meaningful values.

Read visible cached/displayed values only. Do not execute formulas, macros, external references or links; do not expose original filenames, hidden sheets/rows/columns, comments, properties, attachments or formula text. A visible sheet title may carry vital context (for example a sheet per country), so it is kept locally and rendered as a scoped caption that the normal privacy compiler sanitizes like other visible text; it is never emitted raw in errors, logs, metadata or an unguarded model send. Retain existing upload/archive/XML/pixel/page/cell limits, add aggregate worksheet/text limits, and refuse malformed or over-budget inputs with value-free errors. Merged data cells must not duplicate amounts or operations; merged/title headers must not misassign private columns.

Validate real generated XLSX/CSV/PDF binaries through authenticated upload, local preparation, compiler, sealed storage, source reuse and captured provider/MCP outputs. Cover title rows, merged/repeated headers, multiple visible sheets/pages, unknown columns, private values in decision columns and the converse. Generated fixtures are synthetic documents, not claimed customer evidence. Keep a separate file-input cohort; do not relabel, replace or waive the previous failed narrative study, existing safety gates or unresolved model-confidence findings. No paid study follows automatically from engineering tests.

## Recommended design

### 1. One automatic compiler, two enforcement boundaries

Add `backend/internal/confidential/` with policy, detection, typed projections, token vocabulary, sealed storage, model guards and output views. Keep related units in separate small files/packages rather than adding another large handler.

- Compile a sanitized case/product projection **before** routing, prediction, planning and agent/tool execution. Keep tokens throughout downstream model/tool turns; never re-identify a shared model response that another model call will consume.
- Wrap every actual raw model client beneath retry, pacing, hedge, spend and fallback wrappers. Independently gate `Embedder.Embed`. Validate the final provider request, not a partial request JSON: `Message.Parts` is explicitly omitted by its JSON tag.
- Check system/user/assistant/tool text, tool arguments/descriptions/schemas and JSON schemas; only trusted generated protocol IDs pass through unchanged. Preserve provider thought signatures exactly, but accept them only with provenance from the same sanitized context/recipient. Unknown or legacy signatures cannot be assumed safe.
- Build external CROSS queries from a public-field allowlist; never send arbitrary private tool queries to a public search service. Use local public retrieval when a query cannot be safely formed. No raw fallback.
- Unknown caller classification, unavailable privacy service, invalid policy/key, unsafe media or failed sanitization returns a typed safe error before an external send. Existing literal public health probes have explicit trusted constant-data scope, not a user-selectable bypass. Pinned cases are not automatically exempt.

### 2. Automatic detection with measured limits

Combine structured-field extraction, bounded local patterns/checksums, document-field/column roles, entity inventories inferred from existing case/company/supplier/contact fields, legal-suffix detection and a vetted local named-entity detector if feasibility evidence supports it. Handle Unicode/escaped strings with source-offset tracking. No external/cloud model receives raw data to perform redaction.

Pin and verify detector/OCR dependency versions, licenses and offline resource requirements during the first phase; do not invent an existing NER capability. Test natural names/company aliases separately from easy email/phone matches. Ambiguous unsupported structures produce a clear machine-readable refusal, not a prompt asking the customer to scrub PII. Preserve typed legal fields rather than applying phone/account regexes to every number. For entity-specific legal checks, use authorized local matching where possible; do not substitute a token and pretend it is a valid named-party legal match.

### 3. Case-version contexts, not disposable one-call maps

Use cryptographically random, opaque typed tokens (at least 128-bit entropy), stable within a case-version context and shared across concurrent votes, plan variants and chat/tool turns. Never use a public hash of a name.

- Persist reverse maps and needed originals sealed with `envelope.NewSealer(master, purpose)` and context-bound AAD containing tenant/case/source/policy/context versions. Use a dedicated privacy master key; do not reuse audit/session/webhook secrets.
- Keep vocabularies only as long as the corresponding case/history retention requires. Use separate short-lived operation leases; completion of one call must not destroy the only map needed to render a saved case or later chat.
- Source mutation creates a new context/version. Re-tokenize historical context inside the trusted compiler when needed; do not merge unrelated contexts or expose old identifiers while constructing a model view. Key rotation re-seals; policy/recipient changes invalidate pending sends and caches.
- Recheck authorization and current versions at acquisition/send. Case deletion/retention removes maps, upload references and derived caches; late outputs cannot resurrect deleted contexts. Detect unknown/forged tokens rather than looking them up across tenants.

### 4. Files must be prepared before vision inference

Today images/PDFs go to the model unchanged. Add local preparation so protection is real:

- Reuse `media.Sniff`, `Budget.Check` and existing byte/page/pixel limits. Parse CSV/XLSX/text through existing intake parsers where available, including a deliberate policy for hidden fields/metadata.
- Add bounded local PDF rendering and OCR for currently supported printed BOM/spec images and PDFs. **Send sanitized OCR text/layout, never the original pixels/PDF.** This avoids leaving logos, signatures, hidden text or metadata in a supposedly redacted binary document.
- Use an isolated, pinned Tesseract/Poppler-style runtime dependency if the feasibility spike confirms quality. The necessary backend **Dockerfile/runtime dependency change** is part of this feature, not a change to cloud resources, deployment workflows or Terraform. Preserve non-root execution, limit subprocess time/output/resources, use opaque temporary filenames, and delete temporary originals.
- Do not market rejection as successful media protection. Low-confidence/unreadable/unsupported inputs fail clearly and count as lost coverage. OCR and image/PDF utility must pass the evidence gates before claiming those inputs supported. Do not silently delete existing media capability from the final feature; refusal is an intermediate safety stage, not the end deliverable.
- Direct upload returns server-minted opaque case/source IDs. Prefer keeping only the prepared source and sealed source fields needed for the case; do not introduce indefinite original-file storage or a new bucket unnecessarily.

### 5. MCP/API output is a separate boundary

- Derive tenant/policy/purpose from `httpapi.principalOf`, independently of metering. An HTTP header must not authorize a raw view or a privacy exemption.
- Preserve `mcpserver.isolated(ctx)` and re-authentication. Set only a trusted model-audience marker in-process, without inheriting outer principal privileges. API-key/MCP results default to sanitized views; a new tool/field must not silently return raw REST JSON.
- Sanitize **both** MCP text and structured results, including errors, lists, scenarios, drafts, review records and nested tool outputs. `trim()` currently removes bulky fields, not PII.
- Human display/download uses a separate verified application-session/case-role path. Do not return a raw-export capability to the external model. This is not DLP against an authorized person deliberately copying data out.
- MCP media tools accept uploaded source IDs instead of putting base64 files through the chat model. IDs are references, not authorization: recheck the authenticated connection principal on every lookup; do not return credentials that grant access to originals or human-only exports. Explain normal upload/reference use; no local client installation or manual redaction. Raw content already pasted into a third-party chat cannot be retroactively protected.
- Add concise default-on status/limitations to the normal product, privacy/data-handling copy and MCP documentation. Workspace policy describes configured processing, not a fictional legal approval or worldwide compliance assertion.

### 6. Cache and legacy migration are mandatory

Check scope before any legacy cache/result lookup. Namespace encrypted cache storage by tenant, context/source version and policy/recipient version; an unsalted content hash is insufficient. Apply the same principle to near-miss/scope-reader caches, plan-flight deduplication, idempotency and SSE state. Lazy-compile authorized legacy cases into the new context; never return a legacy raw payload directly to MCP.

Reuse `blob.Store.Get/Put(ctx, ...)` via a namespacing/encryption decorator at server composition: verified engine/verifier caches have no private in-memory hit before that store. This preserves their legal acceptance logic while isolating state. In-memory caches outside that store need an explicit scoped wrapper or replacement. No secret identifiers in keys, logs, audit labels or error strings.

## Implementation sequence and critical files

Each milestone ends with focused tests and engineering review. No external specialist review gate.

1. **Update the contract and freeze feasibility protocol.** Revise the old spec/plan and issue #999 to this confirmed automatic/product-wide scope. Add `eval/privacy/` protocol and development/reserved fixtures. Record chosen detector/OCR versions and licenses. Establish baseline capability/latency/cost before enabling privacy by default.
2. **Compiler and lifecycle core.** New `backend/internal/confidential/{policy,detect,projection,vocab,store,guard,view,...}.go` and tests; reuse `envelope/sealer.go`, `blob.Store`, the sealed webhook-store pattern and retention interfaces. Test concurrency, versioning, opaque IDs and stale/deleted contexts first.
3. **Raw-send and cache enforcement.** Wire guards at `backend/cmd/server/main.go` (`newBase`, `buildModels`, `newEngineModel`) and `japan.go`; add separate embedding enforcement. Add purpose-bound constructor wrappers and scoped blob/cache wrappers, preserving retries/votes/protocol metadata safely. Cover health/public-system callers explicitly.
4. **Product workflows.** Integrate at `backend/internal/httpapi/{principal,cases,media,stream,...}.go`, `caseagent/agent.go`, extraction and other call-site adapters. Sanitize before origin/specialist/rule, plan/verifier, chat/what-if, tariff/scope and related workflows. Public external tool queries use a safe projection. Review every model constructor/caller with an AST allowlist like `logsafe/astguard_test.go`.
5. **Local file preparation.** Extend `internal/media`, add a bounded OCR/document-preparation adapter, update `internal/extract` to consume sanitized text/layout, and make the isolated runtime dependency addition in `backend/Dockerfile`. Preserve advertised supported printed-image/PDF paths where measured safe; test unknown/unreadable cases explicitly.
6. **Direct upload, MCP and human views.** Update `internal/mcpserver/{server,tools,media,answers,...}.go`, HTTP serializers and upload-reference routes. Minimal required frontend work in `src/lib/{api/client,media-upload,use-case,...}`, product/business upload components and privacy/status copy: automatic upload/reference flow, clear errors, no manual scrubber or approval modal. Remove inappropriate raw browser persistence where needed.
7. **Measure, harden and release.** Complete paired gateway studies, all existing relevant regressions, independent engineering review, exact-head CI and actual application/MCP smoke checks. Update roadmap/claims only for proven implemented and deployed paths. Keep the PowerPoint and unrelated features untouched.

## Verification

- **Privacy:** at least 400 independently labelled planted-secret/adversarial cases. Capture actual final provider payloads, tool queries/results, MCP outputs, logs and cache keys. Require zero known-value escapes and zero cross-tenant map access; separately publish detector recall/precision by entity/input class. Zero known escapes is not proof that a detector finds all PII.
- **Legal/functional preservation:** exact typed country, code/edition, process ordering, value/unit/denominator and missingness preservation in final rendered requests. Protect canonical functional IDs and citation IDs. Test names embedded in legal narratives and numeric values resembling phone/tax IDs.
- **Utility:** at least 200 reserved source-grounded cases, distinct from development, with three paired repeats if the remaining approved budget permits. Compare original versus automatic minimization and stronger minimization before selecting the final policy. Include correctness, answer coverage, unsafe confident decisions and all errors/blocks. Engineering gate: observed agreement/coverage within two percentage points and zero new unsafe confident decisions; report uncertainty/dependence, never a new blind/population-accuracy claim. Inconclusive results drive a concrete fix/retest, not a false pass.
- **Media:** OCR confidence/layout/field preservation, malformed/oversized/rotated documents, hidden text/metadata and QR/logo/signature cases; prove no original binary is sent. Evaluate added OCR overhead separately. The earlier ≤250ms warm text-preparation target for ≤12k runes remains a target, not an achieved SLA.
- **Compatibility:** use `llm.Fake.Calls()` plus recording HTTP transports; preserve tool names/IDs/signatures, multi-turn/nested what-if and votes. Test forged caller/audience headers, absent metering, retries/fallback, legacy caches, source edits, rotation, deletion and restart. Raw REST serializers must not reach model-audience clients.
- **Commands:** focused `go test -race ./internal/confidential ./internal/httpapi ./internal/mcpserver ./internal/llm ./internal/envelope ./internal/retention ./internal/logsafe`, existing engine/verifier/cache suites, then `go vet ./...`, `go test ./...`, `go test ./cmd/server` and `go run ./cmd/claimscheck`. Frontend unit scripts for MCP proxy/media/access/roles/logging plus lint/build. Build the actual container and drive real upload → case ID → MCP origin/plan/chat → authorized human view, using synthetic/public inputs only.
- **Scientific/budget controls:** preregister and freeze before paid scoring; retain every attempt/rejected variant. Programme cap is $1,000 cumulative, not a spending target. Experiments use the approved LiteLLM gateway only, never Vertex; no fine-tuning or secret/provider-host disclosure.

## Delivery safeguards, not artificial review gates

- Worktree is clean at `07522e9e`; remote main is `a42d9d05` (documentation merge). Synchronize safely onto a new feature branch after approval; no destructive Git operations.
- `eval-slice.yml` is currently **active**, and a main-branch change under engine/router/clarify/verifier triggers Vertex evaluation. Prefer the verified constructor/blob-adapter seams above so those directories need not change. Check the final diff before push/merge. Do not weaken privacy correctness to evade the trigger or silently change the workflow; any unavoidable watched-path change needs the conflicting automation resolved before merge, while implementation/testing can continue.
- A dedicated shared privacy key and deployment recipient configuration are genuine activation prerequisites. Missing configuration must block protected sends, not select raw mode. Develop/test with isolated test keys; do not substitute an existing unrelated secret. No workflow/Terraform edits or new cloud resources in the feature PR. Report built-versus-deployed status truthfully if real configuration/permissions remain unavailable.
- Keep existing production provider settings unchanged; assess the actual deployed adapter as well as gateway utility evidence. Make no automatic promise of completing all media/agent coverage within the old 6–12-day single-turn estimate.
