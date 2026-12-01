package confidentialtest

import (
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

func TestMemStoreConformance(t *testing.T) {
	RunStoreSuite(t, func() confidential.Store { return NewMemStore() })
}
