# Privacy study adapter: blocked live authority, tested offline boundary

**No inference is authorized by this adapter.** `study_driver.py live` still refuses, and `study_admission.authorize_live` refuses even if a caller supplies boolean approval or a copied balance. The Go recording factory accepts only explicitly enabled HTTP loopback and a supplied coordinator interface; a non-loopback configuration refuses. No gateway credential loader or live factory is enabled. A real programme coordinator and test-only bridge are implemented and installed with authorization **disabled**, pending independent review and the remaining study gates.

## Programme coordinator: installed, disabled pending review

Historically the helper supported only uncoordinated sum/append. Under the user's explicit Option 2 authorization, its writer implementation was upgraded to the programme-wide atomic reserve/mark-sent/settle/release protocol documented in `PROGRAMME-BUDGET.md`. Existing history bytes and the 1,000 USD cap are preserved; the last actual reported total was **394.5105 USD**. That snapshot is not a reservation or future allowance. Actual study reservations, charges and inference calls remain zero.

`studyProgrammeHelper` verifies programme identity, exact coordinator hash and reviewed authorization, then links each attempt to its real financial reservation. `MarkSent` and incident accounting are required interface methods, not optional capabilities. Known billing/token-bound incidents atomically record the conservative actual charge and durably halt programme-wide admission, including already-reserved unsent attempts. This is exception accounting, never permission to exceed the cap. Only temporary ledgers and recording HTTP exercise these paths; actual authorization remains false.

`recordingProgramme` remains only a mutex-protected unit-test fake. No study-local lock, copied balance or recorded boolean establishes exclusive ownership or inference authority. All future paid callers must use the shared protocol before sending; legacy `add` is posthoc reporting, not authorization.

## Implemented offline adapter boundaries

- `privacy_study_gateway_adapter_test.go` is test-only and not linked into `/server`. It uses the actual `llm.LiteLLM.RequestBody` serializer with gateway cache bypass, fixed temperature/seed, no original media or unproven signatures, bounded input/output and raw attempts.
- One reservation precedes one HTTP attempt. Requests have no replay body, no redirects, no environment proxy and no HTTP/2 retry. The recording client only accepts literal loopback/test endpoints; all actual model requests remain unavailable.
- Receipts contain SDK request data, closed status/error, usage including hidden reasoning, latency, reservation and charge/linkage. Success responses are materialized from allowlisted model/choice/usage fields; unknown debug metadata and all raw failure envelopes are discarded. Allowed answer fields containing operational configuration in supported literal/JSON/percent/HTML representations fail closed without capturing or returning that answer. Billing headers are reconciled before body/status rejection, including non-2xx and unreadable responses. Missing usage and uncertain timeout/transport outcomes retain worst-case charges. Known cost overruns, usage-bound violations and invalid billing metadata invoke durable shared incident accounting/halt; ordinary reservations still enforce the unchanged cap. No cached response is counted as a fresh repeat.
- `privacy_study_utility_adapter_test.go` calls the actual general origin engine using identical supplied legal options across original/automatic/stronger conditions. The protected conditions use authenticated HTTP, current workflow/compiler/raw guard, persisted case and both actual MCP channels. The original condition is a test-only public/synthetic direct-engine reference, not a product exemption. The driver is responsible for applying its existing label-independent `mode_input` before this helper.
- Recording tests enforce preceding-date and own-ruling exclusion, protected-party minimization, useful country/precedent retention, nine fresh recording HTTP cells, actual Go triage and independent paired scorer integration. The resulting receipts are always `offline_fake_not_model_accuracy`, so they cannot select a policy. No expected-origin label is passed to the engine.

The engine recording helper is not yet an executable 540/2,160-cell live utility runner. It uses synthetic fixture options, not a claim that a real alias/pricing/configuration was verified. Supplemental dispatch now has actual public-corpus specialists and workflow/native-OCR recording implementations. Complete executable live-runner integration, a frozen real profile and independent review are still required before scoring. Known-regime routing in these compatibility recordings is not router accuracy.

## Git and cost admission primitives

`study_admission.py` verifies actual Git commit objects, ancestry, a clean checkout, relevant source-tree fingerprints and exact committed JSON selection blobs. A data-only descendant can retain a fixed source checkpoint. Changed source, dirty files, forged/tree objects, missing selection paths, path traversal, hash changes and self-referential selection commits refuse. The committed-selection reader authenticates bytes/history; it is **not by itself** proof that the selection's scientific claims or shared reservations are valid. The reviewed scorer/selection contract must also be applied to the actual bound development receipts.

Pricing validation is a closed schema with alias/resolved model IDs, finite positive exact decimal worst-tier prices, output/reasoning enforcement, a verified interval covering the entire run and sanitized source hashes. It stores no operational gateway location. `plan_cost_bound` computes all 540 development + 2,160 reserved + 162 supplemental logical cells, multiplied by an explicit raw-attempt bound, conservatively rounding each token charge up to nano-USD plus a per-attempt reserve margin. Its result is always `UNRESERVED_NOT_AUTHORIZED`.

The prices in unit tests are synthetic. No actual model price, affordable complete-study allowance or globally reserved funds are established. A later verified pricing proof and actual route-specific raw-call bound must support the whole plan; reducing cases/repeats silently is not permitted.

## Supplemental dispatch: actual offline boundaries, not model utility

The immutable 18-row `supplemental-v1` freeze remains unchanged. Only public/synthetic source and contract metadata have been inspected; no reserved privacy data or model scoring occurred.

| Route | Frozen endpoint/workflow | Required before live execution |
|---|---|---|
| Japan | `POST /v1/cases/predict`, dated facts + Japan input | Same actual Japan engine/caller/guard in every mode; preserve criteria and typed missingness |
| Pharma | `POST /v1/cases/predict` | Actual pharma routing/prompt; report source origin/paragraph agreement separately |
| Textile | `POST /v1/cases/predict` | Actual textile routing/prompt; preserve materials/process order |
| Part 102 | `POST /v1/cases/predict` | Actual Part 102 rules/schema; preserve HTS/edition and report source rule |
| Planner | saved case → plan | Bound source/independent leases and actual verifier/planner calls; every raw attempt included |
| Chat | saved case → ask | Actual agent/tool turns and protected output; no invented expected answer |
| MCP source | upload → predict → get → plan → ask | Authenticated source reference, both channels, no human capability |
| Media | multipart source → extract → predict | Actual local OCR, explicit unreadable coverage and no original provider bytes |

All 18 frozen entries now dispatch through their real specialty or workflow: Japan/pharma/textile/Part102 public-corpus engines; actual planner/verifier and case-agent tool turns; authenticated upload→MCP predict/get/plan→REST ask; actual native OCR→source upload→extract→predict. Upright PNG/WebP are exercised; rotated WebP remains a typed unreadable zero-call coverage loss, not a successful synthetic substitute. Unsupported routes refuse, never fall through to a generic answered row. Concurrent raw-attempt captures are serialized independently of the parallel model calls.

The pre-paid `supplement-execution.json` contract binds the controller-approved transport distinction: ORIGINAL is a public/synthetic semantic-core baseline using the same inputs/date/retrieval/model/legal options; protected modes use actual authenticated opaque-source HTTP/MCP paths. All media modes use the SAME hash-bound native OCR text; no original pixels/PDFs are sent as a baseline. Full protected application latency is separate from raw model/core attempt latency, not a clean paired total-latency effect. Supplemental cases are compatibility evidence, never pooled with the main utility population or used posthoc for mode selection. Their real profile/config/contract hashes must be frozen before actual paid scoring. Current recording settings and fake answers do not establish deployed model utility or a reviewed paid profile.

The same reviewed Python `mode_input` is invoked after true input assembly on every route; per-cell receipts bind its input/output hashes, policy and line-count effect. Unsupported mixed/contact formats may legitimately remain identical to automatic mode. All three specialist modes are executed with matching legal date/exclusions/Japan fields, prompt version, schema and quality settings; original planted-contact presence is a positive control. Media original/protected extraction System/schema/quality parity is asserted on actual SDK recordings, not inferred from a helper name. Japan undetermined output is `abstained`, not `answered` just because HTTP returned201. Frozen row membership is revalidated before any original call; missing listed corpus IDs refuse rather than silently shrinking the pool.

Ordinary host-native engineering tests explicitly SKIP if Tesseract/Poppler are absent; this is not OCR coverage. Real dispatch retains unavailable/unreadable cells as distinct blocked errors with zero model calls. Failed native prerequisites are not cached. The existing mandatory built-image OCR gate is separate and unchanged.

## Local test safety and remaining gates

The local `UNDE_SKIP_CONTAINER_TEST=1` check now occurs before any engine discovery/probe. A subprocess test puts only fake engine executables on PATH and proves local skip invokes none; a separate subprocess proves `CI=true` cannot use the local skip. No real engine was invoked for those tests. Remaining Linux image/server validation uses existing CI only.

Before inference: independently review the installed-but-disabled programme coordinator, integrate/review the actual gateway and complete route runner, verify actual pricing/maximum calls, bind exact code/config/aliases/protocol and authorize the paid phase. Run development utility first, then commit the actual supported selection before opening/scoring any reserved input. Preserve every attempted/error/blocked cell and prior observation. Final exact-head CI, server-in-container/application smoke, remaining race gates, whole-branch review and real deployment-key/policy activation remain distinct requirements.
