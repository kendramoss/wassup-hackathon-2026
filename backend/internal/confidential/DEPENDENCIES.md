# Confidential core: third-party dependencies

Local, embedded, offline. No remote detector, no model download, no training.

| Module | Version | go.sum `h1` | License | Used for |
|---|---|---|---|---|
| `github.com/jdkato/prose/v3` | v3.3.2 (tag, released 20 Nov 2026) | `9UQrXy0jtQvCD/flF3lDGLwI85aYPzZQK4Weo9+cF3o=` | MIT (LICENSE sha256 `c20b1011...2761`); embedded trained artifacts under the same terms | English PERSON / ORGANIZATION recognition (`ner.go`) |
| `gopkg.in/neurosnap/sentences.v1` | v1.0.6 | `v7ElyP020iEZQONyLld3fHILHWOPs+ntzuQTNPkul8E=` | MIT (LICENSE.md sha256 `5613bf9b...e01a`) | Required by prose's segmenter; segmentation is switched off in our call |
| `github.com/neurosnap/sentences` | v1.0.6 (go.sum only) | `iBVUivNtlwGkYsJblWV8GGVFmXzZzak907Ci8aA0VTE=` | MIT | Not linked into the binary. `go mod tidy` records it because prose v3.3.2 lists it in its own go.mod as an indirect requirement of the `sentences.v1` mirror; added by tidy, nothing imports it |
| `golang.org/x/text` | v0.40.0 (already a direct dependency of the module) | in `go.sum` | BSD-3-Clause | NFKC folding in `normalize.go`, `vocab.go` |

Embedded model files (linked into the binary through `go:embed`, verified by the module `h1` above):

- `ner/maxentmodel/en.bin`, 4,477,414 bytes, sha256 `3c8f8e0edd05e0c94fa20a7df2706d31bca3aac19d0607e9fdac7b7ebb595903`
- `tag/aptagmodel/en.bin`, 1,877,993 bytes, sha256 `031ef22b05a03ea31ebc154bffd396e8497360546671d48f7b921f20ef4c9345`

`TestDependencyPins` fails if `go.mod` or `go.sum` drift from these pins or if a `replace` appears for either module.

## Local document preparation (OCR and PDF rendering)

Images and scanned PDFs are never sent to a model. They are rendered and read locally by native tools, and only the recognised text layout (`internal/media/ocr*.go`) goes on to the guarded model call. The tools are installed by the backend `Dockerfile` runtime stage, not by Go modules, and run as separate non-root processes with fixed arguments, a minimal environment, per-call timeouts, an output cap and (where `prlimit` exists) address-space, CPU and file-size limits.

| Component | Pinned version | Source and pin | License | Used for |
|---|---|---|---|---|
| Debian 12 "bookworm" slim base | image digest `sha256:2c7d65be...962a1f` | `debian:bookworm-slim@sha256:...` in the `Dockerfile` | Debian free-software licenses; per-package copyright files kept in `/usr/share/doc` | Runtime base (replaces distroless so the native tools can be installed) |
| Tesseract OCR | `tesseract-ocr` 5.3.0-2 | Debian snapshot archive dated by `DEBIAN_SNAPSHOT` in the `Dockerfile`; the build fails if the installed version differs | Apache-2.0 | Text, positions and per-word confidence of rendered pages (LSTM engine, `--oem 1`) |
| Tesseract language data | `tesseract-ocr-eng` and `tesseract-ocr-osd` 1:4.1.0-2 | same snapshot | Apache-2.0 | English text model; orientation/script detection for rotated scans |
| Leptonica | pulled in by Tesseract (`liblept5`) | same snapshot | BSD-2-Clause (upstream; the Debian copyright file ships in the image) | Image decoding for Tesseract |
| Poppler | `poppler-utils` 22.12.0-2+deb12u3 | same snapshot | GPL-2 or GPL-3 (Debian copyright file); invoked only as the separate `pdftoppm` process, never linked into the server | Rendering PDF pages to pixels |

What is read from a file: only the VISIBLE rendered pixels of each page. PDF metadata, XMP, embedded files, annotations' hidden payloads, off-by-default layers, invisible and white text, JavaScript, forms data, EXIF/ICC/text chunks of images, QR payloads and signature or logo images are never extracted or passed on. A page whose text cannot be read with enough confidence is reported as lost coverage; if no page is readable the request is refused. There is no raw-media fallback.

Measured behavior, supported scope and limits are in `.superpowers/sdd/2026-11-29-default-on-product-privacy/task-5-report.md`. Tested: printed English (Latin script) text in PNG, JPEG and PDF, upright or rotated by 90/180/270 degrees (not for WebP, where only upright was read), from one synthetic table layout. Not tested: handwriting, other scripts or languages, photographs of curved or skewed pages, stamps over text, merged table cells. Confidence scores and the size heuristics do not detect script or handwriting, so such inputs can be read as wrong text with high confidence; they are not guaranteed to be refused or flagged. Punctuation that may carry a value (a sign, decimal, percent, slash or range mark) is kept or marked `[unclear]`, never dropped; only table border and rule glyphs are discarded.

## Recognizer behaviour and measured limits

- Only PERSON and ORGANIZATION labels are used. Places (GPE) are never redacted.
- English only. Statistical, not a guarantee. It misses bare names without context; `ner.go` therefore also shows delimiter-separated name-shaped cells to the model behind a neutral frame, and `detect.go` adds patterns, field roles, legal-suffix company names and the case's own entity inventory. Product and material words (a list in `ner.go`) and agency names are never treated as people or companies.
- Every `confidential.Service` requires the NER: `NewService` refuses a detector without it, and `Report.NEREnabled` records that it ran.
- All-capitals names are recognised only through cell framing or a cue word ("from", "signed by", "Attn", ...); a bare all-capitals name in prose without a cue is missed.
- Development measurements (synthetic transport-dev and utility-dev only; reserved fixtures were never read) are logged by `TestDevTransportMeasurement` and `TestDevUtilityMeasurement`. The detector was tuned against those fixtures, so the numbers are development floors, not recall estimates. Fixture companies all carry legal suffixes, so company recall on suffix-less real names is unmeasured.

## Licenses

### github.com/jdkato/prose/v3 (MIT)

    MIT License
    
    Copyright (c) 2017-2026 Joseph Kato
    
    Permission is hereby granted, free of charge, to any person obtaining a copy
    of this software and associated documentation files (the "Software"), to deal
    in the Software without restriction, including without limitation the rights
    to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
    copies of the Software, and to permit persons to whom the Software is
    furnished to do so, subject to the following conditions:
    
    The above copyright notice and this permission notice shall be included in all
    copies or substantial portions of the Software.
    
    THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
    IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
    FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
    AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
    LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
    OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
    SOFTWARE.

    Embedded tag/NER trained artifacts are distributed under the same terms.
    Derived components (averaged perceptron tagger, Punkt customizations) retain their upstream MIT notices in the module sources.

### gopkg.in/neurosnap/sentences.v1 (MIT)

    The MIT License (MIT)
    =====================
    
    Copyright (c) 2015 Eric Bower
    
    Permission is hereby granted, free of charge, to any person obtaining a copy
    of this software and associated documentation files (the "Software"), to deal
    in the Software without restriction, including without limitation the rights
    to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
    copies of the Software, and to permit persons to whom the Software is
    furnished to do so, subject to the following conditions:
    
    The above copyright notice and this permission notice shall be included in all
    copies or substantial portions of the Software.
    
    THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
    IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
    FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
    AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
    LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
    OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
    SOFTWARE.
