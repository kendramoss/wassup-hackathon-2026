package confidential_test

import (
	"context"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"strings"
	"testing"
)

func TestRebaseCannotPopulateAnUnrelatedProjector(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1", "c2")
	compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c2", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		return e.svc.RebaseCase(context.Background(), alice("t1"), scope("t1", "c1", 1), p)
	})
	if !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("unrelated destination accepted: %v", err)
	}
}

func TestRebaseRelatedCaseHistoryNeverReturnsOriginals(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, old := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	var out string
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 2), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		if err := e.svc.RebaseCase(context.Background(), alice("t1"), scope("t1", "c1", 2), p); err != nil {
			return err
		}
		var err error
		out, err = p.Text(confidential.FieldFree, old)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Oddleigh") || out == old || confidential.TokenPattern.FindString(out) == "" {
		t.Fatalf("not safely reprojected: %q", out)
	}
}
