package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// #1199: the heat gun sample PDF, uploaded as a source, is read by the local
// OCR into its 13 parts and 4 steps by code, with no model call.
func TestHeatGunPDFSourceDraftsByCodeWithoutAModel(t *testing.T) {
	for _, bin := range []string{"tesseract", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not installed here", bin)
		}
	}
	pdf, err := os.ReadFile("../extract/testdata/heatgun-bom-1199.pdf")
	if err != nil {
		t.Fatal(err)
	}
	ocr, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	hs, raw, keys := sourceFilesHarness(t, ocr)
	key := issueSourceKey(t, keys, "owner")
	body, ct := mediaBody(t, []upload{{"heatgun-bom.pdf", "application/pdf", pdf}}, map[string]string{"name": "Heat gun", "family": "motorised_tools_small_appliances"})
	req := httptest.NewRequest(http.MethodPost, "/v1/sources", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-API-Key", key)
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("upload %d %s", rec.Code, rec.Body)
	}
	var up map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &up)
	before := len(raw.Calls())
	client := mcpClient(t, hs, map[string]string{"X-API-Key": key})
	res, draft := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": up["source_id"]})
	if res.IsError {
		t.Fatal(text(res))
	}
	if n := len(raw.Calls()) - before; n != 0 {
		t.Fatalf("the draft made %d model calls: %.3000s", n, stringMustJSON(raw.Calls()[before]))
	}
	var d struct {
		Source  string `json:"source"`
		Product struct {
			Components []struct{ ID, Name, Group, Country string } `json:"components"`
			Operations []json.RawMessage                           `json:"operations"`
		} `json:"product"`
	}
	b, _ := json.Marshal(draft)
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if d.Source != "ocr" || len(d.Product.Components) != 13 || len(d.Product.Operations) != 4 {
		t.Fatalf("source %q, %d parts, %d steps: %s", d.Source, len(d.Product.Components), len(d.Product.Operations), b)
	}
	if pb, _ := json.Marshal(d.Product); strings.Contains(string(pb), "[unclear]") {
		t.Fatalf("unread cells must be left empty: %s", pb)
	}
}
