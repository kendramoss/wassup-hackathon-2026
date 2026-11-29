package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func requireStudyNativeTools(t *testing.T) {
	t.Helper()
	for _, name := range []string{"tesseract", "pdftoppm"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("native OCR evidence unavailable: %s not installed; mandatory built-image OCR gate is separate", name)
		}
	}
}

func TestPrivacySupplementalMediaModesShareExactNativeText(t *testing.T) {
	requireStudyNativeTools(t)
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	var row studySupplemental
	for _, candidate := range rows {
		if candidate.ID == "privacy-media-bom150.png" {
			row = candidate
		}
	}
	bound := ""
	var originalSystem, originalSchema, originalMax any
	originalWire := ""
	for _, mode := range []string{"original", "automatic_tokenization", "stronger_minimization"} {
		m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { writeStudyGatewayText(w, studyMediaRecordingAnswer) })
		m.cfg.MaxOutputTokens = 8192
		m.cfg.MaxCellAttempts = 16
		result, err := runStudySupplementalCell(t, row, mode, 2, m)
		if err != nil {
			t.Fatal(err)
		}
		hash, _ := result.API["native_text_sha256"].(string)
		if hash == "" || bound != "" && hash != bound {
			t.Fatal("media modes did not share exact bound native text")
		}
		bound = hash
		if mode == "original" && result.TransportDifference == "" {
			t.Fatal("media baseline path difference missing")
		}
		if result.ModeInput.Policy != "closed_nondecision_values_v1" || result.AdapterID != studySupplementAdapterID || len(result.ContractSHA) != 64 {
			t.Fatal("media shared-mode and execution contract missing")
		}
		wireText := (*m.captureForTest)[0].RequestBody
		var wire map[string]any
		if json.Unmarshal([]byte(wireText), &wire) != nil {
			t.Fatal("media recording invalid")
		}
		system := wire["messages"].([]any)[0].(map[string]any)["content"]
		if mode == "original" {
			originalSystem = system
			originalSchema = wire["response_format"]
			originalMax = wire["max_tokens"]
			originalWire = wireText
		} else {
			if originalSystem != system || !reflect.DeepEqual(originalSchema, wire["response_format"]) || originalMax != wire["max_tokens"] {
				t.Fatal("original and protected media extraction prompt/schema/quality settings differ")
			}
			for _, atom := range []string{"Malaysia", "12,500", "9.80", "(blank)"} {
				if strings.Contains(originalWire, atom) && !strings.Contains(wireText, atom) {
					t.Fatal("source-recognized legal media atom lost during privacy projection")
				}
			}
		}
	}
}

const studyMediaRecordingAnswer = `{"product":"Manufactured article","components":[],"operations":[],"plants":[],"stated_component_count":null,"unreadable":[],"notes":[],"origin_country":"Vietnam","essential_character":"assembly","decisive_step":"assembly","confidence":0.6,"reasoning":"Offline response; missing rows need review."}`

func TestPrivacySupplementalMediaUsesActualNativeOCRNotPixels(t *testing.T) {
	requireStudyNativeTools(t)
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Route != "media" {
			continue
		}
		t.Run(row.ID, func(t *testing.T) {
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				// Recording-only extraction and prediction outputs are not accuracy evidence.
				writeStudyGatewayText(w, studyMediaRecordingAnswer)
			})
			m.cfg.MaxOutputTokens = 8192
			m.cfg.MaxCellAttempts = 16
			result, err := runStudySupplementalCell(t, row, "automatic_tokenization", 0, m)
			if strings.Contains(row.SourcePath, "rot90") {
				if err == nil || result.Outcome != "blocked_unreadable" || len(*m.captureForTest) != 0 {
					t.Fatalf("unsupported rotated input not counted as refusal: %v %+v", err, result)
				}
				return
			}
			if err != nil || result.Outcome != "answered" {
				t.Fatalf("native media workflow not run: %v %+v", err, result)
			}
			if len(*m.captureForTest) < 2 {
				t.Fatal("actual extraction and prediction not recorded")
			}
			source, readErr := os.ReadFile(filepath.Join("../../..", row.SourcePath))
			if readErr != nil {
				t.Fatal(readErr)
			}
			for _, a := range *m.captureForTest {
				if strings.Contains(a.RequestBody, base64.StdEncoding.EncodeToString(source)) || strings.Contains(a.RequestBody, "data:image") {
					t.Fatal("original media crossed raw SDK")
				}
			}
			if result.API["native_text_sha256"] == "" || result.API["native_text_sha256"] == nil {
				t.Fatal("actual native prepared text binding missing")
			}
		})
	}
}
