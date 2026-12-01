package main

import (
	"log/slog"
	"os/exec"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// mediaPreparer starts the local OCR preparer used for image and PDF
// import. When the native tools are missing or unhealthy the server still
// starts; image and PDF import then refuses with ocr_unavailable and nothing
// is sent to a model. There is no raw-media fallback.
func mediaPreparer(logger *slog.Logger) extract.Preparer {
	cfg := media.Config{}
	if p, err := exec.LookPath("prlimit"); err == nil {
		cfg.Prlimit = p
	}
	o, err := media.NewOCR(cfg)
	if err != nil {
		logger.Warn("local OCR unavailable; image and PDF import will refuse", "err", logsafe.Err(err))
		return unavailablePreparer{}
	}
	logger.Info("local OCR ready")
	return o
}
