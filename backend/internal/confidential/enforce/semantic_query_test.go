package enforce_test

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

func semanticToken(t *testing.T, f *fixture, ctx context.Context, op *enforce.Operation) string {
	t.Helper()
	view, err := f.rt.Service().OpenContext(ctx, alice("tenant"), op.Ref(), confidential.PurposeCustomerWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	token, ok := view.Lookup(confidential.ClassPerson, secretName)
	if !ok {
		t.Fatal("missing person token")
	}
	return token
}

func semanticIndex() *retrieval.BM25 {
	return retrieval.NewBM25([]domain.Ruling{
		{ID: "manufacturing", Facts: "steel made in Vietnam"},
		{ID: "person-noise", Facts: "person person person person"},
	}, func(r domain.Ruling) string { return r.Facts })
}

func TestSemanticQueryOwnedTokensDoNotPolluteBM25(t *testing.T) {
	f := newFixture(t)
	ctx, op := f.bind(t, "tenant", "semantic")
	token := semanticToken(t, f, ctx, op)
	idx := semanticIndex()
	allow := func(domain.Ruling) bool { return true }
	want, _ := idx.Search(context.Background(), "steel "+secretName, 2, allow)
	got, err := idx.Search(ctx, "steel "+token, 2, allow)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("hits %d vs %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Ruling.ID != want[i].Ruling.ID || got[i].Score != want[i].Score {
			t.Fatalf("token metadata changed semantic retrieval: got %+v want %+v", got, want)
		}
	}
	if _, err := f.model.Generate(ctx, llm.Request{Model: "safe-model", Messages: []llm.Message{{Role: llm.RoleUser, Content: "steel " + token}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(wire(f.lastCall(t)), token) {
		t.Fatal("retrieval projection changed model representation")
	}
}

func TestSemanticQueryHybridAndRawEmbeddingOmitOwnedTokens(t *testing.T) {
	f := newFixture(t)
	ctx, op := f.bind(t, "tenant", "semantic")
	token := semanticToken(t, f, ctx, op)
	var seen [][]string
	embedder := f.rt.GuardEmbedder(recordingEmbedder{&seen}, "semantic-query")
	vectors := retrieval.NewVectors("safe-model", 2)
	vectors.Add("manufacturing", "document-one", []float32{1, 0})
	vectors.Add("person-noise", "document-two", []float32{0, 1})
	hybrid := &retrieval.Hybrid{BM25: semanticIndex(), Vectors: vectors, Embedder: embedder, Candidates: 2}
	if _, err := hybrid.Search(ctx, "steel "+token, 2, func(domain.Ruling) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || strings.Contains(seen[0][0], token) || strings.Contains(strings.ToLower(seen[0][0]), "person") {
		t.Fatalf("embedding included opaque metadata: %q", seen)
	}
	seen = nil
	if _, _, err := embedder.Embed(ctx, "safe-model", []string{"steel " + secretName}, 2); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || strings.Contains(seen[0][0], secretName) || strings.Contains(seen[0][0], "[PERSON_") {
		t.Fatalf("fresh embedding projection retained identity metadata: %q", seen)
	}
}

func TestSemanticQueryRejectsForeignAndEndedPrivateContexts(t *testing.T) {
	f := newFixture(t)
	ctx, op := f.bind(t, "tenant", "semantic")
	other, otherOp := f.bind(t, "tenant", "other")
	foreign := semanticToken(t, f, other, otherOp)
	idx := semanticIndex()
	if _, err := idx.Search(ctx, "steel "+foreign, 1, func(domain.Ruling) bool { return true }); err == nil {
		t.Fatal("foreign token acquired query authority")
	}
	op.End()
	if _, err := idx.Search(ctx, "steel", 1, func(domain.Ruling) bool { return true }); err == nil {
		t.Fatal("ended operation acquired query authority")
	}
}
