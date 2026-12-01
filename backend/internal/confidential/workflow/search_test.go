package workflow

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
	"strings"
	"testing"
	"time"
)

type searchCapture struct {
	queries []string
	reads   []string
}

func (s *searchCapture) Search(_ context.Context, q string, _ time.Time, _ map[string]bool) ([]verifier.Hit, error) {
	s.queries = append(s.queries, q)
	return nil, nil
}
func (s *searchCapture) Read(_ context.Context, id string, _ time.Time, _ map[string]bool) (string, error) {
	s.reads = append(s.reads, id)
	return "public facts", nil
}
func TestPublicSearchNeverUsesAnArbitraryPrivateQuery(t *testing.T) {
	remote, local := &searchCapture{}, &searchCapture{}
	s := PublicSearcher{Remote: remote, Local: local}
	private := "Tarquin Oddleigh confidential@example.test private order 123456"
	if _, err := s.Search(context.Background(), private, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if len(remote.queries) != 0 || len(local.queries) != 1 {
		t.Fatal("unsafe query reached remote")
	}
	ctx := WithPublicProduct(context.Background(), &domain.Product{HTS: "5208.11", Plants: []domain.Plant{{Country: "Thailand"}}})
	if _, err := s.Search(ctx, private, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if len(remote.queries) != 1 || !strings.Contains(remote.queries[0], "5208.11") || strings.Contains(remote.queries[0], "Oddleigh") {
		t.Fatalf("remote query %v", remote.queries)
	}
	_, _ = s.Read(ctx, "private@example.test", time.Now(), nil)
	if len(remote.reads) != 0 {
		t.Fatal("unvalidated ruling identifier sent")
	}
}
