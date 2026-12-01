package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// promotedFile lists the rulings added to the production pool after the
// published figures were measured (eval/rescore/promote_pool.py, #943).
const promotedFile = "eval/rescore/promoted.json"

// The figures and checksums in docs/claims-reconciliation.md describe the pool
// the held-out results were scored on. Rulings promoted later are left out of
// every count and hash here, so the document stays true; the manifest names
// each promoted ruling, so the earlier pool is the committed one minus them.
type promotedSet struct{ labels, usmca map[string]bool }

func readPromoted(root string) (promotedSet, error) {
	p := promotedSet{map[string]bool{}, map[string]bool{}}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(promotedFile)))
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	var m struct {
		Promotions []struct {
			Rulings []string `json:"rulings"`
			USMCA   []string `json:"usmca"`
		} `json:"promotions"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return p, err
	}
	for _, e := range m.Promotions {
		for _, id := range e.Rulings {
			p.labels[id] = true
		}
		for _, id := range e.USMCA {
			p.usmca[id] = true
		}
	}
	return p, nil
}

// dropFor returns the promoted ids to leave out of a shipped pool file. The
// frozen eval/data labels hold none.
func (p promotedSet) dropFor(rel string) map[string]bool {
	switch filepath.ToSlash(rel) {
	case "backend/data/labels.jsonl":
		return p.labels
	case "backend/data/labels_usmca.jsonl":
		return p.usmca
	}
	return nil
}

// publishedBytes is a pool file's bytes without the promoted rulings' lines.
func publishedBytes(root, rel string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, unwrapPath(err)
	}
	p, err := readPromoted(root)
	if err != nil {
		return nil, err
	}
	drop := p.dropFor(rel)
	if len(drop) == 0 {
		return b, nil
	}
	var out bytes.Buffer
	for _, line := range bytes.SplitAfter(b, []byte("\n")) {
		var v labelRow
		if json.Unmarshal(bytes.TrimSpace(line), &v) == nil && drop[v.Ruling] {
			continue
		}
		out.Write(line)
	}
	return out.Bytes(), nil
}

func bytesSum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// publishedSums is eval/SHA256SUMS as it was before any promotion: without the
// promotion manifest's line.
func publishedSums(root string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(sumsFile)))
	if err != nil {
		return nil, unwrapPath(err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(promotedFile))); err != nil {
		return b, nil
	}
	var out []string
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if m := manifestRow.FindStringSubmatch(strings.TrimSpace(line)); m != nil && m[2] == "rescore/promoted.json" {
			continue
		}
		out = append(out, line)
	}
	return []byte(strings.Join(out, "")), nil
}
