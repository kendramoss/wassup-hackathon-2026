// Command ocrcheck prepares one image or PDF read from standard input with
// the same local OCR the server uses and prints a JSON summary. It exists so
// that the built backend image can be exercised end to end (see
// internal/media/container_test.go): the check runs the image's own
// tesseract and pdftoppm as the image's non-root user. It reads no
// environment secrets, makes no network call and never prints a file name.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

type result struct {
	OK         bool               `json:"ok"`
	Error      string             `json:"error,omitempty"`
	Code       string             `json:"code,omitempty"`
	UID        int                `json:"uid"`
	Text       string             `json:"text,omitempty"`
	Engine     media.Engine       `json:"engine"`
	Unreadable []media.Unreadable `json:"unreadable,omitempty"`
	Pages      []media.PageStats  `json:"pages,omitempty"`
	StartupMS  int64              `json:"startup_ms"`
	PrepareMS  int64              `json:"prepare_ms"`
}

func main() {
	os.Exit(run(os.Stdin, os.Stdout))
}

func run(in io.Reader, out io.Writer) int {
	res := result{UID: os.Getuid()}
	b, err := io.ReadAll(io.LimitReader(in, media.MaxTotalBytes+1))
	if err != nil || len(b) > media.MaxTotalBytes {
		res.Error = "input unreadable or too large"
		return emit(out, res, 2)
	}
	info, err := media.NewBudget().Check(b)
	if err != nil {
		res.Error = err.Error()
		return emit(out, res, 2)
	}
	cfg := media.Config{}
	if p, err := exec.LookPath("prlimit"); err == nil {
		cfg.Prlimit = p
	}
	start := time.Now()
	ocr, err := media.NewOCR(cfg)
	res.StartupMS = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		if pe, ok := err.(*media.PrepareError); ok {
			res.Code = string(pe.Code)
		}
		return emit(out, res, 3)
	}
	res.Engine = ocr.Engine()
	start = time.Now()
	p, err := ocr.Prepare(context.Background(), []media.Input{{Info: info, Data: b}})
	res.PrepareMS = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		if pe, ok := err.(*media.PrepareError); ok {
			res.Code = string(pe.Code)
		}
		return emit(out, res, 4)
	}
	res.OK, res.Text, res.Unreadable, res.Pages = true, p.Text, p.Unreadable, p.Pages
	return emit(out, res, 0)
}

func emit(out io.Writer, r result, code int) int {
	if err := json.NewEncoder(out).Encode(r); err != nil {
		fmt.Fprintln(os.Stderr, "write failed")
		return 1
	}
	return code
}
