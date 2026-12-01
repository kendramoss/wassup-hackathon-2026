# Corpus refresh and monthly re-scoring

Two offline jobs keep the rulings current and the accuracy figures honest (D931; #883, #884). Neither changes what production answers: they write files under `eval/`, and a person decides what to merge.

## 1. Refresh: find new rulings

```bash
make refresh DATE=2026-12-01
```

| Source | How new rulings are found | Output |
|---|---|---|
| CBP (CROSS) | `go run ./cmd/corpus refresh` walks ruling numbers past the highest one any earlier probe index found (New York and Headquarters), and walks again the last 1,500 numbers no index found, because CBP posts rulings after their number is issued. About one request a second. | `eval/refresh/<date>/cbp_probe.jsonl` (every number tried), `cbp_report.json` |
| Japan Customs | `eval/jp/refresh.py` re-reads the published list with `crawl.py` (robots.txt checked, requests at least 1.1 s apart) and downloads only detail pages not seen before. | `eval/refresh/<date>/jp_report.json`, `jp_new_rulings.jsonl` |

Each report lists every new ruling with its checks: the raw file parses, the ruling has a date and a facts section, and it is not already labelled. Japan's report also lists rulings Japan Customs withdrew from its list; they stay in the frozen corpus.

Raw CBP JSON goes to `data/corpus/raw/` and raw Japan HTML to the directory given as `JP_RAW`; neither is committed. A run that stops part way is finished by running it again with the same `DATE`: numbers and pages already fetched are skipped.

No model calls. Takes about 30 to 60 minutes, almost all of it the polite one-request-a-second walk.

## 2. Monthly re-scoring: score production on what is new

Once a refresh has found new rulings, the month's test set is built, frozen, pre-registered, then scored once.

1. **Label and freeze** (no model calls):

   ```bash
   make rescore-build MONTH=2026-12 REFRESH=2026-12-01
   ```

   CBP: `corpus final2-label` labels the new origin rulings with the regex labeller and writes their facts; `eval/rescore/build_split.py` applies the D150 rule (substantial transformation, facts naming two or more countries, one held origin, a facts section) and refuses any ruling scored before. Output: `eval/rescore/<month>/labels.jsonl`, `facts/`, `splits.json`.

   Japan: when the refresh found new rulings, copy `jp_new_rulings.jsonl` to `data/jp/fresh-<MMDD>/rulings.jsonl`, then run `eval/jp/translate.py . --data data/jp/fresh-<MMDD>` (gateway, about $0.003 a ruling) and the label step of D919. The split is `fresh_<MMDD>`.

2. **Pre-register.** Copy [rescore/TEMPLATE.md](rescore/TEMPLATE.md) into a new `docs/DECISIONS.md` entry, fill it in, commit and push it before any model call.

3. **Score once** (gateway; about $0.01 a CBP case and $0.02 a Japan case):

   ```bash
   make rescore-run MONTH=2026-12
   ```

   CBP: `eval run -split monthly -confirm-final -router` with the production precedent pool (`backend/data/labels.jsonl` and `backend/data/facts`; the month's rulings are cases only, never precedents, because they are promoted on the next 1st). Japan: `jpeval candidate -split fresh_<MMDD>`.

4. **Record.** `eval/rescore/summarize.py . --month <month>` writes `eval/rescore/<month>/result.json` (accuracy with a 95% Wilson interval, next to the earlier held-out figures) from `eval/results/RUNLOG.jsonl`. Add the results entry to `docs/DECISIONS.md`.

5. **Drift check** (D948, runs at the end of `make rescore-run`). `go run ./cmd/evaldrift record -month <month>` (from `backend/`) adds the month to `eval/rescore/history.json`, recomputes `eval/rescore/drift.json` and prints one line: `ok ...` or `DRIFT cbp <month>: ...` when the month's accuracy is statistically below all earlier figures pooled (one-sided Fisher exact test, p ≤ 0.01, at least 20 cases). Commit both files with the results entry. `go run ./cmd/evaldrift check` reproduces every verdict from the history alone, offline. To tell people, set `EVAL_DRIFT_ALERTS=on` with the server's environment and run `go run ./cmd/evaldrift emit -month <month>`: a system audit event and an `eval.drift` webhook to every workspace endpoint subscribed to it. Without the flag nothing is sent.

A month with no new rulings is recorded as such (the result file says `cases: 0`); nothing is scored.

## 3. Schedule and the production pool

`.github/workflows/refresh.yml` (#943) runs the refresh on the 1st and 15th at 02:00 UTC. On the 1st it also:

1. **Promotes** every earlier frozen month into the production pool (`make promote-pool BEFORE=<this month>`, no model calls, no network).
2. **Freezes** the new month with `make rescore-build`. The new month stays a held-out test set; the next 1st promotes it.

It pushes the results to a branch `refresh/<date>` and opens an issue that lists what was promoted. GitHub Actions may not open pull requests in this repository, so a person opens the PR.

Promotion (`eval/rescore/promote_pool.py`) appends the month's labelled rulings to `backend/data/labels.jsonl`, their facts to `backend/data/facts`, and the Part 102 rulings to `backend/data/labels_usmca.jsonl`. The frozen `eval/data` labels, which published results and studies pin by hash, are not touched; the shipped files start with them byte for byte. The Part 102 rulings are those in the month's `labels_usmca.jsonl`, written at freeze time from the raw text. It never removes a ruling and a second run changes nothing. `eval/SHA256SUMS` pins the manifest, and `make verify-data` checks the prefix.

Each promotion is recorded in `eval/rescore/promoted.json` (month, date, source commit, ruling ids). A published held-out result stays tied to the pool it was scored on: that pool is the committed one minus the ids promoted later, and git history holds every earlier version. `docs/claims-reconciliation.md` and `go run ./cmd/claimscheck` count that earlier pool, not the promoted rulings. A later re-score uses only rulings after the last promoted window.

To promote by hand: `make promote-pool MONTH=2026-12`. The 28 Sep to 13 Nov 2026 window (`eval/data/labels_final2.jsonl`) is `make promote-pool FINAL2=1`.

| Job | When | Needs |
|---|---|---|
| Refresh | 1st and 15th of each month, 02:00 UTC | Network only; about 1 hour |
| Pool promotion | 1st of each month, before the new month is frozen | Nothing; no model calls |
| Re-scoring | 1st of each month, after the refresh | The gateway key; under $5 a month at recent volumes; a person to pre-register and merge |

Pre-registration needs a person (or an agent acting for one) to commit the entry before scoring, so the re-scoring step should open a pull request rather than merge itself. Scoring stays by hand.
