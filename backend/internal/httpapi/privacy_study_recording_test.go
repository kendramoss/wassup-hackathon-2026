package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
)

func TestPrivacyUtilityRecordingRehearsalCannotSelectPolicy(t *testing.T) {
	c := domain.Case{ID: "H000003", Date: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), Facts: "Supplier: Cedar Arc Industries\nAssembly occurs in Mexico."}
	var receipts []map[string]any
	for _, mode := range []string{"original", "automatic_tokenization", "stronger_minimization"} {
		for repeat := 0; repeat < 3; repeat++ {
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { answerGateway(w) })
			result, e := runStudyUtilityCell(t, mode, repeat, c, m, nil, engine.Options{Model: "fixture-model", MaxOutputTokens: 512})
			if e != nil {
				t.Fatal(e)
			}
			receipt := studyUtilityRecordingReceipt(c.ID, mode, repeat, result, *m.captureForTest)
			if receipt["evidence_kind"] != "offline_fake_not_model_accuracy" {
				t.Fatal("recording receipt misrepresented as live model")
			}
			receipts = append(receipts, receipt)
		}
	}
	dir := t.TempDir()
	fixturePath, receiptPath := filepath.Join(dir, "fixture.json"), filepath.Join(dir, "cells.json")
	h := sha256.Sum256([]byte(c.Facts))
	fixture := map[string]any{"id": c.ID, "split": "dev", "kind": "utility", "payload": c.Facts, "payload_sha256": hex.EncodeToString(h[:]), "expected_origin": map[string]any{"country": "Mexico"}}
	write := func(path string, value any) {
		raw, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(fixturePath, fixture)
	write(receiptPath, receipts)
	script := `import importlib.util,json,pathlib,sys
p=pathlib.Path(sys.argv[1]);s=importlib.util.spec_from_file_location('score',p);m=importlib.util.module_from_spec(s);s.loader.exec_module(m)
f=json.loads(pathlib.Path(sys.argv[2]).read_text());cells=json.loads(pathlib.Path(sys.argv[3]).read_text())
r=m.score([f],cells,resamples=50)
assert r['complete'] and r['modes']['original']['cells']==3
assert r['modes']['original']['coverage']==1 and r['modes']['automatic_tokenization']['coverage']==1
assert r['input_evidence_kinds']==['offline_fake_not_model_accuracy']
assert m.select(r,{})['mode'] is None
print('9 actual recording HTTP cells; offline evidence cannot select a policy')
`
	cmd := exec.Command("python3", "-I", "-B", "-c", script, "../../../eval/privacy/study_scoring.py", fixturePath, receiptPath)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("recording-to-scorer rehearsal failed: %v\n%s", e, out)
	}
}
