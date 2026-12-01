package media

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRuntimePinIsVerifiedMultiPlatformIndex(t *testing.T) {
	raw, e := os.ReadFile("testdata/runtime-index.json")
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(raw)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	docker, e := os.ReadFile("../../Dockerfile")
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(docker), "FROM debian:bookworm-slim@"+digest) {
		t.Fatal("runtime pin is not the verified multi-platform index")
	}
	var index struct {
		MediaType string `json:"mediaType"`
		Manifests []struct {
			Platform struct {
				OS           string `json:"os"`
				Architecture string `json:"architecture"`
			} `json:"platform"`
		} `json:"manifests"`
	}
	if e = json.Unmarshal(raw, &index); e != nil {
		t.Fatal(e)
	}
	arches := map[string]bool{}
	for _, m := range index.Manifests {
		if m.Platform.OS == "linux" {
			arches[m.Platform.Architecture] = true
		}
	}
	if !arches["amd64"] || !arches["arm64"] {
		t.Fatal("runtime index missing supported platforms")
	}
}
