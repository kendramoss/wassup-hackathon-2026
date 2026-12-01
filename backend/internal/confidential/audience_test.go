package confidential_test

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"testing"
)

func TestModelAudienceMarkerIsOnlyInProcess(t *testing.T) {
	ctx := context.Background()
	if confidential.ModelAudience(ctx) {
		t.Fatal("default model marker")
	}
	if !confidential.ModelAudience(confidential.WithModelAudience(ctx)) {
		t.Fatal("missing trusted marker")
	}
}
