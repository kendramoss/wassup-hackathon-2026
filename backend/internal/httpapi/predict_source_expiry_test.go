package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func postPredictJSON(t *testing.T, hs harness, key string, body map[string]any) (int, map[string]any, string) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/cases/predict", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func TestPredictAcceptsSourceExpiryAndSourceID(t *testing.T) {
	hs := newHarness(t, RegimeGeneral)
	code, out, raw := postPredictJSON(t, hs, "", map[string]any{
		"date": "2026-11-28", "facts": "Paper napkins made in Indonesia.\n",
		"source_id": "src_" + strings.Repeat("a", 40), "source_expires_at": "2026-12-01T00:00:00Z",
	})
	if code != http.StatusCreated {
		t.Fatalf("source_id with source_expires_at: %d %v", code, out)
	}
	if strings.Contains(raw, "source_expires_at") {
		t.Fatalf("the expiry is echoed back: %s", raw)
	}
}

func TestPredictUnknownFieldIsNamedWithoutItsValue(t *testing.T) {
	hs := newHarness(t, RegimeGeneral)
	code, out, raw := postPredictJSON(t, hs, "", map[string]any{
		"date": "2026-11-28", "facts": "Paper napkins made in Indonesia.\n",
		"supplier_nmae": "Zephyrine Holdings Ltd",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d %v", code, out)
	}
	if !strings.Contains(raw, "supplier_nmae") || strings.Contains(raw, "Zephyrine") {
		t.Fatalf("the error must name the field and never its value: %s", raw)
	}
}

func TestPredictSourceExpiryWithPrivacyOnAcceptsAFileSource(t *testing.T) {
	hs, _, keys := sourceFilesHarness(t, nil)
	key := issueSourceKey(t, keys, "owner")
	code, up := postSource(t, hs, key, []upload{{"costs.xlsx", xlsxMIME, bomWorkbook(t)}})
	if code != http.StatusCreated {
		t.Fatalf("upload %d %v", code, up)
	}
	body := map[string]any{"source_id": up["source_id"], "date": "2026-11-28"}
	c0, o0, _ := postPredictJSON(t, hs, key, body)
	body["source_expires_at"] = up["expires_at"]
	c1, o1, raw := postPredictJSON(t, hs, key, body)
	if c0 != http.StatusCreated || c1 != http.StatusCreated {
		t.Fatalf("without expiry %d %v; with expiry %d %v", c0, o0, c1, o1)
	}
	for _, v := range []string{srcSupplier, srcContact, srcEmail} {
		if strings.Contains(raw, v) {
			t.Fatalf("response leaks %q", v)
		}
	}
}

func TestPredictSourceExpiryNullIsIgnoredAndWrongTypeIsRefused(t *testing.T) {
	hs := newHarness(t, RegimeGeneral)
	base := func() map[string]any {
		return map[string]any{"date": "2026-11-28", "facts": "Paper napkins made in Indonesia.\n"}
	}
	b := base()
	b["source_expires_at"], b["source_id"] = nil, nil
	if code, out, _ := postPredictJSON(t, hs, "", b); code != http.StatusCreated {
		t.Fatalf("null reference fields: %d %v", code, out)
	}
	b = base()
	b["source_expires_at"] = 12345
	code, _, raw := postPredictJSON(t, hs, "", b)
	if code != http.StatusBadRequest || !strings.Contains(raw, "source_expires_at") {
		t.Fatalf("a number for source_expires_at: %d %s", code, raw)
	}
}
