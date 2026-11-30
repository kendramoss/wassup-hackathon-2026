package enforce_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/corpus"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

func TestSemanticQueryActualDevelopmentRanking(t *testing.T) {
	labels, err := corpus.LoadLabels("../../../data/labels.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := corpus.Load(labels, "../../../data/facts")
	if err != nil {
		t.Fatal(err)
	}
	index := retrieval.NewBM25(pool.Rulings(), engine.PrecedentText)
	raw, err := os.ReadFile("../../../../eval/privacy/fixtures/utility-dev.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	seen := 0
	for scanner.Scan() {
		var row struct {
			ID, Payload string
			Source      struct{ Ruling string }
		}
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		if row.ID != "U-D-0044" && row.ID != "U-D-0052" {
			continue
		}
		seen++
		t.Run(row.ID, func(t *testing.T) {
			ruling, ok := pool.Get(row.Source.Ruling)
			if !ok {
				t.Fatal("missing public development source")
			}
			original := domain.Case{ID: row.ID, Facts: row.Payload, Date: ruling.Date, Exclude: []string{row.Source.Ruling}}
			f := newFixture(t)
			f.grant("tenant", row.ID)
			var projected domain.Case
			compiled, err := f.rt.Service().Compile(context.Background(), alice("tenant"), f.scope("tenant", row.ID, 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
				var e error
				projected, e = p.Case(original)
				return e
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx, operation, err := f.rt.BindCompiled(context.Background(), alice("tenant"), confidential.PurposeCustomerWorkflow, compiled)
			if err != nil {
				t.Fatal(err)
			}
			defer operation.End()
			allow := retrieval.PrecedentFilter(original)
			want, err := index.Search(context.Background(), original.Facts, 5, allow)
			if err != nil {
				t.Fatal(err)
			}
			got, err := index.Search(ctx, projected.Facts, 5, allow)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(want) {
				t.Fatalf("hit counts %d != %d", len(got), len(want))
			}
			for i := range want {
				if got[i].Ruling.ID != want[i].Ruling.ID || got[i].Score != want[i].Score {
					t.Fatalf("rank %d: got %s %.9f want %s %.9f", i, got[i].Ruling.ID, got[i].Score, want[i].Ruling.ID, want[i].Score)
				}
			}
		})
	}
	if scanner.Err() != nil || seen != 2 {
		t.Fatalf("development cases not loaded: %d/%v", seen, scanner.Err())
	}
}
