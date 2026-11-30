# document-input-v1: synthetic real-file cohort

Nine synthetic files (XLSX, CSV, PDF, one deliberately corrupt workbook). They are generated, not customer evidence, and contain invented private canaries.

- `files/` holds the exact frozen bytes that are uploaded. `manifest.json` binds each case to its SHA256, size, format and generator version (`document-input-v1/gen-1`). The test refuses bytes that do not match the manifest. Regeneration was byte-identical in the recorded run, but the frozen bytes, not regeneration, are authoritative.
- `labels.json` is the independent label set: private values, vital facts, order, per-part quantity/unit/cost/code/edition, missingness. It was written before the detector ran. JSON here is metadata and labels only; it is never an upload.
- The driver is `backend/internal/httpapi/privacy_document_cohort_test.go`. It uploads each file by authenticated multipart, reuses the sealed source through HTTP and both MCP tools, saves a case, and records what a recording provider received.

Run (offline, no network): set `UNDE_COHORT_REPORT_DIR` to an untracked directory to keep `results.jsonl` and `summary.json`. `UNDE_COHORT_WRITE=1` rewrites the frozen bytes and manifest; do not use it to make a run pass.

The test passes when the report is complete. Findings are recorded as findings and are not asserted away. A recording fake model proves what was sent, not what a model answers; no accuracy or utility result is claimed. PDF cases use real native OCR (tesseract, pdftoppm, pdfinfo); if those tools are missing the PDF cases are reported as not run.
