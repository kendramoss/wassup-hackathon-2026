# Default-on privacy: preregistered feasibility fixtures

Task 1 of the [default-on product privacy plan](../../docs/superpowers/plans/2026-11-29-default-on-product-privacy.md), under the [approved design](../../docs/superpowers/specs/2026-11-29-default-on-product-privacy-design.md). This directory freezes the evaluation contract and the fixtures **before any model, detector or OCR run**. It contains no results. A frozen protocol is a contract, not evidence that detection, OCR or utility preservation works. Changing `protocol.json`, a fixture or a source invalidates any later scored result.

## Freeze version

This is freeze version 2. Version 1 (commit 61556b94) was never scored; it was replaced because its validator accepted tampered protocols, freeze lists, source paths and unlabelled values, and because metric and mode-selection rules were undefined. No timestamp is asserted in the files: the freeze is identified by the hash of `FREEZE.sha256` and dated by the git commit that first contains it. The operational definitions (cells and denominators, paired non-inferiority, the deployed triage predicate for unsafe confident decisions, escape matching and normalization, detector versus guard evidence, repeats, and development-only mode selection) are under `evaluation` in `protocol.json`.

## Files

| File | Role |
|---|---|
| `protocol.json` | Scope, detection classes, preserved legal fields, caller purposes, lifecycle, fail-closed outcomes, output channels, the three modes, repeats, gates, budget, independence statements, authoring limits, fixture hashes |
| `sources.json` | Committed public source files with SHA-256 and the exact selection rule |
| `fixtures/transport-{dev,reserved}.jsonl` | 114 development and 456 reserved synthetic transport/PII cases |
| `fixtures/utility-{dev,reserved}.jsonl` | 60 development and 240 reserved source-grounded utility cases |
| `FREEZE.sha256` | Hashes of the protocol, sources and fixtures |
| `generate.py`, `validate.py`, `test_privacy_protocol.py` | Deterministic generator, validator (rejects tampered or malformed input without crashing) and offline tests, including tree-level tamper tests |

```
python3 -I -B eval/privacy/generate.py . --check
python3 -I -B eval/privacy/validate.py .
python3 -I -B eval/privacy/test_privacy_protocol.py
```

## What the data is

**Transport cases** are authored from templates covering 19 surfaces (prompts, tool arguments and descriptions, MCP structured output, CSV and spreadsheet cells, simulated OCR text, quoted email, legal narrative, escaped Unicode JSON, errors, log and cache keys, embedding input, document metadata, markdown, hidden fields, public search query, multi-turn messages, and negative controls). Each template records every planted span at the moment it writes it, so expected private spans come from authoring, never from a detector. Planted identities are fictitious: invented-syllable names and companies, reserved example domains, TEST-NET addresses, 555-01xx and 7700 900xxx phone ranges, and non-routable identifier formats. The validator rejects a real-looking domain or any value outside those rules, and any authored text carrying an email, URL host or phone number outside reserved ranges. A validator also fails any payload where a fictitious-pool value sits outside a planted span, so labels must be complete.

Each case also labels **preserved legal fields** (country, HTS code and edition, process step, value with unit and denominator, missingness, citation) and **false-positive controls** (numeric strings that resemble phones or tax IDs, CAS numbers, dates, percentages, agency names).

**Utility cases** reuse spent public rulings: verbatim facts sections from `backend/data/facts` and CBP's holding from `eval/data/labels.jsonl`. Development rulings come from the `dev` key of `eval/splits/splits_final.json` and reserved rulings from its `final` key. These are not independent rulings and not a new blind legal-accuracy set: the `final` inputs were used by earlier engine studies. Their use is a paired comparison of the three modes. Only a fictitious submission preamble and signature are authored around the public text. Preserved country/HTS spans and controls inside the facts are literal pattern extractions.

## Split rules

Development and reserved rows are disjoint by id, payload hash, planted value, source ruling and source facts hash (checked by `validate.py`). Fictitious name, company, phone and ID pools are partitioned between splits.

## Limits

- Image and PDF utility is not covered. OCR rows are simulated text layouts; real media evidence is in `eval/challenges/media`, referenced in `sources.json` and owned by the later OCR task.
- Invented company names with legal suffixes do not measure recall on real names. Report per-class numbers separately and never as a population claim.
- Zero known escapes means zero planted values reached an output. It is not a claim that all private data is found.
- Finite templates: reserved rows differ in values and surface mix, not in template families.
- Public ruling facts can contain real, unlabelled party names; only planted values count as escapes.
