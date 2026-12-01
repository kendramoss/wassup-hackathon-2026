package corpus

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Rulings promoted into the pool (eval/rescore/promote_pool.py, #943) are read
// by the loader the server uses, from the files the image ships.
func TestPromotedRulingsLoadFromShippedPool(t *testing.T) {
	data := filepath.Join("..", "..", "data")
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "eval", "rescore", "promoted.json"))
	if err != nil {
		t.Fatal(err)
	}
	var man struct {
		Promotions []struct {
			Name    string   `json:"name"`
			Rulings []string `json:"rulings"`
			USMCA   []string `json:"usmca"`
		} `json:"promotions"`
	}
	if err := json.Unmarshal(b, &man); err != nil {
		t.Fatal(err)
	}
	labels, err := LoadLabels(filepath.Join(data, "labels.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	ulabels, err := LoadLabels(filepath.Join(data, "labels_usmca.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := Load(labels, filepath.Join(data, "facts"))
	if err != nil {
		t.Fatal(err)
	}
	upool, err := Load(ulabels, filepath.Join(data, "facts"))
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Label{}
	for _, l := range labels {
		byID[l.Ruling] = l
	}
	loaded, uloaded := 0, 0
	for _, p := range man.Promotions {
		for _, id := range p.Rulings {
			l, ok := byID[id]
			if !ok {
				t.Fatalf("%s: %s is not in labels.jsonl", p.Name, id)
			}
			if l.Origin() == "" {
				continue
			}
			r, ok := pool.Get(id)
			if !ok || r.Facts == "" {
				t.Errorf("%s: %s is not loaded with its facts", p.Name, id)
			}
			loaded++
		}
		for _, id := range p.USMCA {
			if _, ok := upool.Get(id); !ok {
				t.Errorf("%s: Part 102 ruling %s is not loaded", p.Name, id)
			}
			uloaded++
		}
	}
	if loaded == 0 || uloaded == 0 {
		t.Fatalf("loaded %d pool and %d Part 102 promoted rulings, want some of each", loaded, uloaded)
	}
	if r, ok := pool.Get("N364881"); !ok || r.Origin != "Vietnam" {
		t.Errorf("N364881 = %+v, %v; want the Vietnam windchime ruling", r, ok)
	}
}
