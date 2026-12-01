package extract

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"testing"
)

func TestPrepareSourceUploadDoesNotCallAModel(t *testing.T) {
	m := &mediaNameCapture{}
	x := New(m, "m").WithPreparer(&stubPrep{out: media.Prepared{Text: "Part | Country\nMotor | Thailand"}})
	p, e := x.PrepareMedia(context.Background(), []File{png(20, 20)})
	if e != nil || p.Text == "" {
		t.Fatalf("prepare %v", e)
	}
	if m.request.Model != "" {
		t.Fatal("upload called a model")
	}
}
