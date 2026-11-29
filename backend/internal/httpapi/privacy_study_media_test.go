package httpapi

import (
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivacySupplementalMediaModesShareExactNativeText(t *testing.T) {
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
	}
}

const studyMediaRecordingAnswer = `{"product":"Manufactured article","components":[],"operations":[],"plants":[],"stated_component_count":null,"unreadable":[],"notes":[],"origin_country":"Vietnam","essential_character":"assembly","decisive_step":"assembly","confidence":0.6,"reasoning":"Offline response; missing rows need review."}`

func TestPrivacySupplementalMediaUsesActualNativeOCRNotPixels(t *testing.T) {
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
