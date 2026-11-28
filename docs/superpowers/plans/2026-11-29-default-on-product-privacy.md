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
