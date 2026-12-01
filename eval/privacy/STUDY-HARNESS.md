# Privacy study harness — offline phase

This is engineering instrumentation, **not a model-accuracy result or a release approval**. The original v2 protocol, source list, fixtures and freeze are unchanged. Only development privacy fixtures have been inspected/run. Reserved privacy inputs and labels remain unscored.

## Commands

From the repository root:

```sh
python3 -I -B eval/privacy/test_study_scoring.py
python3 -I -B eval/privacy/test_study_driver.py
python3 -I -B eval/privacy/study_driver.py plan-dev --out /tmp/privacy-dev-plan.json
python3 -I -B eval/privacy/study_driver.py capture-dev --out /tmp/privacy-dev-capture-new
python3 -I -B eval/privacy/study_driver.py score-dev --receipts /tmp/privacy-dev-cells.jsonl --out /tmp/privacy-dev-score.json
python3 -I -B eval/privacy/study_driver.py bind-dev --candidate 499947999dd2247af6a55b10133f2f5a99632d08 --out /tmp/privacy-code-binding.json
```

Output files/directories must not already exist; nothing is overwritten. `bind-dev` additionally requires a clean committed checkout. `score-dev` accepts previously recorded development cells, replays their scope/confidence/regime through the **actual Go triage functions** and frozen defaults, then scores them. It does not infer or manufacture answers. Every missing cell becomes an error and remains in the denominator; duplicates/unplanned cells refuse.

`live` deliberately refuses every provider, including the gateway. Phase 7a has no live adapter, credential loading, network inference or reserved-data command. A reviewed gateway-only adapter and shared-budget reservation receipt are prerequisites for phase 7b; implementing this instrumentation does not authorize spending.

## Actual transport boundaries

The Go adapter lives only in `_test.go`, under `internal/httpapi`, and cannot be linked into the product server. It uses existing real HTTP authentication/workflow/authority/compiler/output middleware and the real raw-client guard. The terminal raw model is a recording fake, not an inference provider. Saved-case GET goes through the actual MCP SDK/client/server and records **both** result channels.

| Surface | Exercised boundary |
|---|---|
| chat, narrative, CSV/Markdown/spreadsheet/hidden/metadata/quoted text | actual authenticated predict → compiler → final raw-client request → saved case → protected MCP |
| tool arguments / escaped JSON | assistant tool-call arguments and tool-result text at the final raw-client guard |
| tool description | tool and response-schema descriptions at that same guard |
| multi-turn | user/assistant/user messages at the raw guard |
| embedding | separate guarded Embed call into a recording embedder |
| log/cache | actual safe HTTP logger; real scoped/sealed blob decorator keys/ciphertext; actual scoped flight key |
| public search | real PublicCROSS allowlist wrapper into a recording search client |
| error | real HTTP fixed-error output after a deliberately injected source-bearing fake-engine error |

All 19 template surfaces are mapped. These text wrappers do **not** prove arbitrary XLSX/HTML rendering or real OCR; their real-binary and application evidence is separate. The public-search probe supplies a typed synthetic public product; it proves arbitrary source queries are not passed through, not that every fixture's legal query is reconstructed. Raw-client captures are logical `llm.Request` objects including explicit `Parts` inspection, not a new live-provider HTTP serialization claim. Original bytes are never attached by these text fixtures; actual OCR receipts are a separate gate.

Capture receipts contain actual API/MCP outputs, raw-client requests, embedding inputs, public query, logs, encrypted cache key/value receipts and stored tokenized cases. Labels are **not** passed to any product code: only the independent scorer sees planted spans after capture. Detector byte offsets are mapped back to source characters for the ≥90%-coverage rule. Class/form/surface/input-kind strata and alterations of controls/preserved spans are separate from final-sink escapes. Normalization uses real JSON/JSON-stream decoding (including UTF-16 surrogate pairs), then percent/HTML/Unicode/component materialization; URL case IDs do not mean the public route word `cases`. Claimed malformed root JSON, lone surrogates, malformed Unicode escapes and exceeded bounds are INVALID/errors, never zero-escape receipts. Valid JSON text values that are truncated prose/display-name excerpts remain fully inspected as text rather than being discarded.

## Initial development capture: NOT MET (historical pre-fix checkpoint)

The initial 114-case capture generated seven observations. Six were scorer false positives: the URL component matcher incorrectly treated the public route segment `cases` as a planted case ID. A failing regression was observed and corrected to match the URL host and final case-ID segment. Both the original seven-observation report and the corrected report are retained locally; no attempt was discarded.

The corrected capture has **one genuine planted-person escape in `stored_case` for development row `T-D-0072`**. The same row's final raw-client request and API/MCP output re-projections do not contain that surname. This does not excuse the persisted-case failure: the frozen final-sink gate includes stored artifacts. No production detector change was bundled to hide it. No zero-escape, default-on utility or release pass is claimed. No reserved input was used to find or debug it.

All 534 labelled legal spans remain present in captured raw-client requests; the detector altered 0/126 controls and 0/534 preserved spans on these tuned development rows. Person detector coverage remains 107/108; other per-class counts are recorded separately, never combined into general recall. Six error-string rows deliberately exercise the real failure serializer and are reported as errors, not successful utility answers.

## Scoring and utility execution contract

- Three modes × three paired repeats; equal case weight, per-repeat spread, every error/block/abstention retained. Missing cells are errors and make the run incomplete. Attempts are nested in the logical cell; their cost sum must equal the cell ledger.
- Country aliases are code-defined and SHA-bound. Actual Go triage is replayed before CLI scoring; the Python receipt check additionally rejects a contradictory route. No easier substitute confidence bar is used.
- The frozen 10,000-resample case bootstrap and secondary country-cluster bounds are deterministic. `supported`, `inconclusive` and `fail` remain distinct. New unsafe confident decisions are paired to the same original-mode case/repeat.
- `run_offline` is injectable orchestration for fake/unit runners and marks **every** receipt `offline_fake_not_model_accuracy`; such receipts cannot select a policy. `mode_input` is label-independent. Stronger minimization uses a **closed field/value grammar**: full email, numeric phone, `Name <email>` contact/author, simple street-only postal field, or supported MIME field. Bare names, unknown fields, free-form addresses and mixed prose remain intact for the normal compiler. Absence of a short process-keyword list is never treated as proof that a line is non-decision data. The automatic runner must still use the actual compiler/guard; the function alone is not tokenization.
- Original mode is an eval-only unmodified public/synthetic reference, intentionally not a production privacy bypass. Its raw planted values are baseline observations, not a privacy pass. Zero-escape candidate gates concern the protected candidates.
- Development-only selection uses agreement/coverage uncertainty, unsafe decisions and complete zero-escape/preservation receipts. It never selects from reserved/fake/incomplete results. No selection has been made: actual development model utility is unrun and transport currently fails.
- `validate_selection` checks the shape/hash bindings of an externally supplied committed-selection receipt; it is **not** a Git authenticity proof. Phase 7b must verify the actual selection-file Git object/commit before opening reserved fixtures. The file cannot self-contain its own commit ID: attach that proven commit externally after committing the selection.
- `OfflineBudget` proves bounded reservation/settlement arithmetic only. It is **not** shared live-budget authorization. Phase 7b must reserve its worst-case allowance in the shared programme ledger first; a local allowance cannot stop another process spending. No model price or total cost is invented here.

## Supplemental freeze

`supplemental-v1/FREEZE.sha256` independently binds 18 compatibility probes: three existing published development inputs each for Japan/pharma/textile/Part102, one public heat-gun source each for planner/chat/MCP workflow, and three media renderings of **one** synthetic printed layout. Source-file and selected-row hashes/primary citations are recorded. No prior campaign is rerun and none of these are new blind/independent legal rulings. Three specialist probes are a compatibility floor, not an accuracy denominator. The supplemental manifest/runner must pass engineering review before actual scoring. Each route is reported separately; no pooling with general-US agreement.

## Pre-paid integrity clarification (fix1, before all real/reserved scoring)

No original protocol, frozen fixture/source hash, relative margin or unsafe-decision threshold changed. The following validity/schema clarifications are bound in the harness code/config before paid evidence:

- JSON integers/decimals/exponents are decoded into a private **raw numeric lexeme leaf**, never binary floats. Inspection retains their exact digits, trailing zeros, signed zero and exponent notation (with the normal case-folding rule), rather than accepting rounded/arithmetic approximations. Numeric leaves return their lexical text directly and cannot become a recursive numeric-string decoding loop. The same bound checks apply, nonfinite artifacts still refuse, and `json_numbers=exact_lexemes_v1` is code/config bound. If a caller already discarded source bytes into a native float, no recovery of lost original digits is claimed.
- Literal prose/JSON facts preserve `+` everywhere, including positive exponents and nonnumeric identifiers; there is no special whole-number exception. Form decoding is confined to recognizable URI query parts, explicitly typed `normalize/escapes(..., query=True)` inputs, or JSON `q/query/query_string/search_query` fields (after Unicode key folding). Unframed `account=...` facts remain literal, not guessed to be forms. A query frame decodes raw `+` as space and `%2B` as literal plus ONCE; later percent layers never reinterpret a decoded plus as another form-space marker. URI paths/fragments remain literal. URL host/case-ID components are extracted before rendering query fields. `text_query_framing=literal_text_form_queries_v1` binds this context rule in config; the external-search adapter supplies its actual query context.
- Eight means **successive encoded decoding layers**, including the initial JSON-root parse and subsequent encoded JSON/string/percent/HTML/Unicode materializations along a path. Ordinary dict/list/key/value traversal does not consume another encoded layer; it has a separate depth64 cap. The tests accept8/reject9 encoded layers and accept64/reject65 structural levels. Limits also cover100,000 visited nodes,4MiB per string and32MiB total inspected text. Over-limit/uninspectable data cannot yield a zero-escape/pass result. This separation was explicitly ruled by the controller before scoring; it is not a silent relaxation after observing a result.
- Eligible transport receipts must identify `schema_version=1`, `split=dev`, the EXACT protected mode, actual-boundary evidence kind, complete114-case inventory, `no_original_binary=true`, zero known escapes, no preserved/control alteration, and the same `study_binding` as utility. The binding has exact candidate/harness commits plus protocol/config/alias hashes. A caller indexing a reserved/wrong-mode receipt under an automatic-mode dictionary key does not change its identity. Unbound exploratory captures remain ineligible. `capture-dev --binding <clean code binding>` checks that full binding against current clean code/config before attaching it.
- Fast synthetic tests may use smaller bootstraps, but policy eligibility requires the frozen10,000 resamples both at report and comparison level. Selection schema version2 additionally binds the config hash and `prepaid-v1-original-answer-and-successful-live-attempt` validity contract. Git authenticity/shared-live-budget checks remain separate7b prerequisites.
- Every answered gateway cell must link `answer_attempt_id` to its own successful `status=answered` raw attempt. Attempt IDs are bounded/unique within and across logical cells/repeats; failed attempts/retries remain costed separately. Cached logical answers are not permitted as fresh repeats. A pre-send budget/privacy block may correctly have zero attempts and remains a zero-agreement/coverage cell without an invented paid call.
- When ORIGINAL has zero answered cells OR no successful live raw attempt, the assay is **INVALID_INSUFFICIENT_REFERENCE_EVIDENCE**. All planned cells/errors/absolute counts remain. Relative0-to0 deltas still follow the unchanged arithmetic but cannot select a policy or establish usable preserved utility. This is an evidence-validity precondition, not an added arbitrary coverage/accuracy floor, and was defined before paid/reserved scoring.

## Subsequent reviewed correction and adapter status

The original failing capture above is retained unchanged. Product correction `3b17203963bea5a31aca4dc137f7b896f722360a` adds an offset-preserving masked-identifier NER view, and the independently reviewed recapture in `evidence/dev-transport-v2-devfix/` reports 114 development cases, zero known-value escapes and no missing labelled legal spans. This is offline fake-model transport evidence, not real-name recall, reserved confirmation or model utility. No mode is selected.

`LIVE-ADAPTER-CONTRACT.md` records current adapter status. The original append-only helper blocker is historical: under explicit Option 2 authorization, the existing programme helper now has atomic reserve/mark-sent/settle/release and durable billing-incident accounting/halt, with unchanged history and ceiling. It is installed **disabled**, pending independent review; the real bridge is exercised only on temporary ledgers. No live capability, actual reservation or inference was enabled. Actual Git-object/source-fingerprint and cost-admission primitives plus recording HTTP/engine/workflow tests are available, but complete route dispatch, verified actual pricing, reviewed programme authority and separate phase authorization remain prerequisites.

## Remaining phase 7b prerequisites

1. Keep the retained before/after development transport receipts and verify new code bindings after further changes; the reviewed fix does not authorize live scoring or a universal privacy claim.
2. Reviewed actual gateway-only utility runner/HTTP body capture, verified pricing and programme-ledger worst-case reservation; no native Vertex/default-provider construction or credential-bearing trace.
3. Actual development utility → committed code/config/protocol/aliases/selection → one reserved run. If gates fail or uncertainty is inconclusive, report that status and use an explicitly superseding protocol for any later retry; do not relabel spent data.
4. Final exact-head CI, real server-in-container/full application smoke, remaining slow race gates and whole-branch review. Dedicated deployment key/policy/IAM availability is a separate real activation condition; no deployment is claimed.

## Prospective execution contract (amendment v2)

This section is a prospective clarification and does not retroactively pass, relabel or select any earlier run. The first development run, its raw v1 flags and its charges stay immutable and ineligible. No threshold (agreement, coverage, bootstrap, new-unsafe, triage, selection) changed.

- **Billable bound versus capability.** Argon keeps a declared model capability of 1,048,576 output tokens (metadata validation is unchanged). The reserved billable bound for one normal single foreground segment, thinking plus visible output, is 65,536 tokens for both aliases, with 1,048,576 input tokens and the 7.2/36 reserve floor. Per attempt this is 9.9100432 USD; four in flight hold 39.6401728 USD. This is conditional on the documented one-upstream-call normal contract; gateway retries and continuations remain unattested, a missing flag is never read as false, and no buffer is claimed as a guarantee. A known charge above the bound is still booked in full with an incident and a shared halt. Request quality settings (8000, Japan 8192), timeouts, retries and pacing are unchanged.
- **Whole logical journal capacity.** The logical journal and result files accept up to 64 MiB (previously 32 MiB), with matching bounded readers. Per-artifact inspection limits are unchanged: 4 MiB per string, 32 MiB inspected text, 100,000 nodes, 64 structural and 8 encoded layers. Exclusive private creation, no-follow, fsync and exhaustion abort behaviour are unchanged.
- **Preservation-role annex v2 (`preservation-role-annex-v2.json`).** The raw v1 field `final_preserved_missing` is still reported in full. A separate named gate, `decision_fact_missing_v2`, drops a country label only when its verified source offsets lie wholly inside an unambiguous source-explicit company name (legal-suffix grammar; a country word that is the first name token also needs an explicit role cue). It is independent of production detectors and model output, contains no case or name exceptions, and keeps the v1 constraint when the role is uncertain. Country facts in manufacturing or supplier lists, process locations and any text outside the name span stay protected. The annex version and SHA, with the v1 protocol SHA, are part of the stable config, the admission, the run record and selection bindings; a report without the annex keeps strict v1 semantics, and the earlier development configuration cannot be accepted for a new reserved admission.
