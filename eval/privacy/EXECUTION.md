# Source-bound privacy study execution

`study_run.py` is an operator harness, not a product privacy bypass. It never enables the programme. Real execution requires reviewed clean source, the existing shared coordinator's explicit authorization, fresh verified admission and sufficient rolling reservations under the unchanged cumulative $1,000 cap.

## Entrypoints

From the repository root, with nonsecret binding variables supplied by the controller:

```sh
python3 -I eval/privacy/study_run.py prepare \
  --phase dev --candidate "$CANDIDATE" --ends-by "$END_UTC" \
  --programme-id "$PROGRAMME_ID" --coordinator-sha256 "$COORDINATOR_SHA" \
  --out "$MANIFEST"

python3 -I eval/privacy/study_run.py run \
  --manifest "$MANIFEST" --out "$NEW_PRIVATE_RUN_DIRECTORY"
```

Preparation makes no inference request and does not grant authority. `run` builds and hashes the exact test binary with offline modules and local-container tests disabled, then invokes `TestPrivacyStudyExecute`. The real Go entrypoint acquires the already-reviewed HTTPS runtime through its anonymous-pipe bootstrap. Credentials, processor address and credential-file locations never appear in arguments or artifacts. There is no live-mode bypass flag or credential override.

The utility grid is fixed: DEV 60 × 3 modes × 3 repeats; RESERVED 240 × 3 × 3. Each utility run also captures the corresponding 114/456 transport fixtures in both protected modes using actual application boundaries and a recording model. Those captures are engineering privacy evidence, **not model accuracy**. Three repeats require fresh raw SDK attempts; per-cell stores/contexts are independent and output-cache responses are refused.

After a COMPLETE, eligible real DEV run supports all frozen gates:

```sh
python3 -I eval/privacy/study_run.py selection \
  --evidence-directory "$DEV_DIRECTORY" --out "$NEW_SELECTION_FILE"
```

This only writes the selection. The controller must commit it as a data-only change before RESERVED preparation. `prepare --phase reserved` additionally requires `--selection-commit`, `--selection-path`, `--selection-sha256` and `--dev-evidence-directory`. Admission recomputes DEV scoring, validates committed evidence hashes and matches actual coordinator settlements before opening reserved inputs. A failed, aborted, all-error-reference, synthetic or inconclusive DEV result cannot create an eligible selection.

Use `run --population supplemental` with a distinct RESERVED manifest/run ID for the same frozen 18 × 3 × 3 compatibility cells. Do not mix supplemental attempts into the main DEV programme run ID: that would correctly fail exact financial linkage. The public execution-metadata ID inventory preserves all 162 tail cells even if authorization fails, without opening case data. These probes are separate from main utility and never select a mode or establish independent legal accuracy.

## Durable evidence and failure semantics

Every run directory is exclusively created with mode 0700; artifacts use mode 0600, exclusive creation and no-follow opens. One synchronized journal covers both aliases and every model role. A reservation/sent audit is fsynced before wire access; finalized raw attempts are fsynced with charge estimates, reported bills, conservative uncertainty and actual IDs. The actual Go engine result and triage chain create logical receipts.

The parent reconciles only the run's own coordinator rows after the child exits. Missing raw captures are recovered as errors with authoritative charges; unresolved SENT/reservations remain conservative. Unknown totals are marked unavailable, never zero. Duplicate/unplanned rows refuse; all fixed planned cells remain in output, including blocked tails. Unattributed charges remain in the global financial total and make the run ineligible.

Case completion cancels/drains active study planner operations and terminal calls, seals the cell against later sends, and records attempts before closure. The run shares the profile's four-call gate across aliases and roles; the 8-second spacing applies only during its overload cooldown. Quality, retries, fallback and privacy lease settings are unchanged.

Primary artifacts: `request.json`, `build.json`, `admission.json`, `plan.json`, `reservations.jsonl`, `attempts.jsonl`, `cells.partial.jsonl`, `attempts.reconciled.jsonl`, `utility.jsonl` (or `supplemental.jsonl`) and `run.json`. Utility adds `transport.json`, `utility-privacy.json`, `score.json` and `selection-result.json` when inspectable. Raw logs remain private and retain exit status. A populated result file is not a success: programme, source, pricing, transport, inspection, process or artifact failures produce an aborted/ineligible run.

No actual provider run, model accuracy result or deployment is established by the synthetic unit/TLS fixtures. Fresh operational admission and exact-head CI remain controller gates before paid execution. Necessary manufacturing facts still reach the configured processor; zero-known-escape measurements are not universal PII recall or anonymity guarantees.
