package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// This file prepares images and scanned PDFs locally, so that only text ever
// reaches a model. Pages are rendered by Poppler (pdftoppm) and read by
// Tesseract. Nothing but the recognised words, their positions and their
// confidence survives: no pixels, no PDF object, no EXIF/XMP/ICC block, no
// hidden or invisible text layer, no attachment, annotation payload or QR
// payload. A document that cannot be read is refused or reported as lost
// coverage; there is no raw-media fallback.

// Code names a preparation refusal. The set is closed and value-free.
type Code string

const (
	CodeUnavailable Code = "ocr_unavailable"  // the local OCR runtime is missing or unhealthy
	CodeUnreadable  Code = "unreadable_media" // no page could be read with enough confidence
	CodeTooComplex  Code = "media_too_complex"
	CodeUnsupported Code = "unsupported_media"
)

// PrepareError is a refusal to prepare media. It never carries file content,
// a file name, a subprocess message or a path.
type PrepareError struct{ Code Code }

func (e *PrepareError) Error() string { return "media preparation refused (" + string(e.Code) + ")" }

// Is lets a refusal of a damaged or unreadable file match ErrRejected.
func (e *PrepareError) Is(target error) bool {
	return target == ErrRejected && e.Code != CodeUnavailable
}

// PublicStatus, PublicCode and PublicMessage give the HTTP layer a fixed
// answer for each refusal.
func (e *PrepareError) PublicStatus() int {
	if e.Code == CodeUnavailable {
		return 503
	}
	return 422
}

func (e *PrepareError) PublicCode() string { return string(e.Code) }

func (e *PrepareError) PublicMessage() string {
	switch e.Code {
	case CodeUnavailable:
		return "reading images and PDFs is unavailable right now, so nothing was sent to a model; try again later"
	case CodeTooComplex:
		return "this file took too long to read locally, so nothing was sent to a model; send fewer or simpler pages"
	case CodeUnsupported:
		return "this file cannot be prepared for reading; send a PNG, JPEG or WebP image, or a PDF"
	}
	return "this file could not be read reliably, so nothing was sent to a model; send a clearer, upright scan or a CSV/Excel BOM"
}

func refuse(c Code) error { return &PrepareError{Code: c} }

// Input is one checked upload.
type Input struct {
	Info Info
	Data []byte
}

// Unreadable is a place whose text could not be read reliably.
type Unreadable struct {
	File int // 1-based position in the upload
	Page int // 1-based; an image is page 1
	What string
}

// PageStats says how well one page was read. It holds no text.
type PageStats struct {
	File, Page       int
	Words, Unclear   int
	MeanConfidence   float64
	Rows             int
	Rotated          int // degrees applied before reading; 0 when upright
	Readable         bool
	RenderMS, OCRMS  int64
	RotationAttempts int
	TextHeight       int // median word height in pixels of the reading used
}

// Prepared is what may be sent to a model instead of the files.
type Prepared struct {
	// Text is the page layout: one row per printed line, cells of a table row
	// separated by " | " with "(blank)" for an empty column, unclear words as
	// "[unclear]".
	Text       string
	Unreadable []Unreadable
	Pages      []PageStats
	Engine     Engine
	RenderMS   int64
	OCRMS      int64
	// Tables is server-internal geometry provenance kept before Text
	// flattens it. Nothing reads it yet; it is never serialised.
	Tables []TableProv `json:"-"`
}

// Engine records the tools that produced the text.
type Engine struct {
	Tesseract string
	Poppler   string
	Lang      string
}

// Config bounds the local tools. Zero values take the defaults.
type Config struct {
	Tesseract, Pdftoppm string // absolute or PATH-resolved executables
	Prlimit             string // optional util-linux prlimit wrapper; "" = none
	TempDir             string // parent of the per-call private directory
	PageTimeout         time.Duration
	TotalTimeout        time.Duration
	MaxStdout           int   // bytes of tool output read
	MaxMemory           int64 // address-space cap through prlimit
	MaxCPUSeconds       int
	RenderLongSide      int // pixels for the longer side of a rendered PDF page
	MinWordConfidence   float64
	MinPageConfidence   float64
	MaxUnclearFraction  float64
	MaxTextBytes        int
}

func (c Config) withDefaults() Config {
	if c.Tesseract == "" {
		c.Tesseract = "tesseract"
	}
	if c.Pdftoppm == "" {
		c.Pdftoppm = "pdftoppm"
	}
	if c.PageTimeout <= 0 {
		c.PageTimeout = 40 * time.Second
	}
	if c.TotalTimeout <= 0 {
		c.TotalTimeout = 120 * time.Second
	}
	if c.MaxStdout <= 0 {
		c.MaxStdout = 16 << 20
	}
	if c.MaxMemory <= 0 {
		c.MaxMemory = 3 << 30
	}
	if c.MaxCPUSeconds <= 0 {
		c.MaxCPUSeconds = 60
	}
	if c.RenderLongSide <= 0 {
		c.RenderLongSide = 3000
	}
	if c.MinWordConfidence <= 0 {
		c.MinWordConfidence = 70
	}
	if c.MinPageConfidence <= 0 {
		c.MinPageConfidence = 75
	}
	if c.MaxUnclearFraction <= 0 {
		c.MaxUnclearFraction = 0.25
	}
	if c.MaxTextBytes <= 0 {
		c.MaxTextBytes = 200 << 10
	}
	return c
}

// OCR is the local preparer. Create it once with NewOCR; it is safe for
// concurrent use and bounds concurrent native processes.
type OCR struct {
	cfg    Config
	run    runner
	engine Engine
	sem    chan struct{}
}

// maxConcurrentPrepares bounds native OCR work per process.
const maxConcurrentPrepares = 2

var (
	tessVersion = regexp.MustCompile(`(?m)^tesseract\s+(\d+\.\d+(?:\.\d+)?)`)
	popVersion  = regexp.MustCompile(`pdftoppm version (\d+\.\d+(?:\.\d+)?)`)
)

// NewOCR checks that the tools run and that Tesseract has the English model,
// and returns a refusal-typed error otherwise. It reads no user data.
func NewOCR(cfg Config) (*OCR, error) {
	cfg = cfg.withDefaults()
	o := &OCR{cfg: cfg, run: execRunner{}, sem: make(chan struct{}, maxConcurrentPrepares)}
	if err := o.probe(); err != nil {
		return nil, err
	}
	return o, nil
}

func (o *OCR) probe() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp(o.cfg.TempDir, "")
	if err != nil {
		return refuse(CodeUnavailable)
	}
	defer os.RemoveAll(dir)
	out, err := o.exec(ctx, dir, o.cfg.Tesseract, []string{"--version"}, nil, true)
	if err != nil {
		return refuse(CodeUnavailable)
	}
	m := tessVersion.FindSubmatch(out)
	if m == nil || !majorAtLeast(string(m[1]), 5) {
		return refuse(CodeUnavailable)
	}
	o.engine.Tesseract = string(m[1])
	out, err = o.exec(ctx, dir, o.cfg.Tesseract, []string{"--list-langs"}, nil, true)
	if err != nil || !bytes.Contains(out, []byte("\neng")) {
		return refuse(CodeUnavailable)
	}
	o.engine.Lang = "eng"
	out, err = o.exec(ctx, dir, o.cfg.Pdftoppm, []string{"-v"}, nil, true)
	if err != nil {
		return refuse(CodeUnavailable)
	}
	pm := popVersion.FindSubmatch(out)
	if pm == nil {
		return refuse(CodeUnavailable)
	}
	o.engine.Poppler = string(pm[1])
	return nil
}

func majorAtLeast(v string, want int) bool {
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n >= want
}

// Engine reports the tool versions found at startup.
func (o *OCR) Engine() Engine { return o.engine }

func (o *OCR) exec(ctx context.Context, dir, name string, args []string, stdin []byte, merge ...bool) ([]byte, error) {
	if o.cfg.Prlimit != "" {
		args = append([]string{
			fmt.Sprintf("--as=%d", o.cfg.MaxMemory), fmt.Sprintf("--cpu=%d", o.cfg.MaxCPUSeconds),
			"--fsize=268435456", "--nofile=64", "--core=0", "--", name}, args...)
		name = o.cfg.Prlimit
	}
	return o.run.Run(ctx, runSpec{Path: name, Args: args, Dir: dir, Stdin: stdin, MaxStdout: o.cfg.MaxStdout, MergeStderr: len(merge) > 0 && merge[0]})
}

// Prepare reads every file locally. Pages that cannot be read are listed in
// Unreadable and absent from Text; if no page at all can be read the call
// is refused. The caller still owns (and must clear) its input bytes.
func (o *OCR) Prepare(ctx context.Context, files []Input) (Prepared, error) {
	if len(files) == 0 {
		return Prepared{}, refuse(CodeUnsupported)
	}
	select {
	case o.sem <- struct{}{}:
		defer func() { <-o.sem }()
	case <-ctx.Done():
		return Prepared{}, refuse(CodeTooComplex)
	}
	ctx, cancel := context.WithTimeout(ctx, o.cfg.TotalTimeout)
	defer cancel()
	dir, err := os.MkdirTemp(o.cfg.TempDir, "")
	if err != nil {
		return Prepared{}, refuse(CodeUnavailable)
	}
	defer os.RemoveAll(dir)

	out := Prepared{Engine: o.engine}
	var text strings.Builder
	readable := 0
	budget := newProvBudget(o.cfg.MaxTextBytes)
	for fi, f := range files {
		var prior *TableProv
		pages, err := o.pages(ctx, dir, f)
		if err != nil {
			return Prepared{}, err
		}
		for pi, pg := range pages {
			st, body, why, unclear, prow, ferr := o.readPage(ctx, dir, pg)
			if ferr != nil {
				return Prepared{}, ferr
			}
			st.File, st.Page = fi+1, pi+1
			out.RenderMS += st.RenderMS
			out.OCRMS += st.OCRMS
			if !st.Readable {
				out.Unreadable = append(out.Unreadable, Unreadable{File: fi + 1, Page: pi + 1, What: why})
				out.Pages = append(out.Pages, st)
				if ctx.Err() != nil {
					return Prepared{}, refuse(CodeTooComplex)
				}
				continue
			}
			readable++
			for _, u := range unclear {
				out.Unreadable = append(out.Unreadable, Unreadable{File: fi + 1, Page: pi + 1, What: u})
			}
			for _, tp := range tablesOf(prow, fi+1, pi+1, prior, budget) {
				out.Tables = append(out.Tables, tp)
				if !tp.Unanchored {
					c := tp
					prior = &c
				}
			}
			fmt.Fprintf(&text, "=== FILE %d PAGE %d ===\n%s\n", fi+1, pi+1, body)
			if text.Len() > o.cfg.MaxTextBytes {
				return Prepared{}, refuse(CodeTooComplex)
			}
			out.Pages = append(out.Pages, st)
		}
		_ = os.RemoveAll(filepath.Join(dir, "f"))
	}
	if readable == 0 {
		return Prepared{}, refuse(CodeUnreadable)
	}
	out.Text = text.String()
	return out, nil
}

// page is one image ready for Tesseract: a file in the private directory.
type page struct {
	path     string
	renderMS int64
	err      error
	canRot   bool // PNG or JPEG: can be turned upright without external tools
}

var errRender = errors.New("render")

// pages turns one file into page images in dir.
func (o *OCR) pages(ctx context.Context, dir string, f Input) ([]page, error) {
	sub := filepath.Join(dir, "f")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		return nil, refuse(CodeUnavailable)
	}
	switch f.Info.MIMEType {
	case PNG, JPEG, WEBP:
		ext := map[string]string{PNG: ".png", JPEG: ".jpg", WEBP: ".webp"}[f.Info.MIMEType]
		p := filepath.Join(sub, "img"+ext)
		if err := os.WriteFile(p, f.Data, 0o600); err != nil {
			return nil, refuse(CodeUnavailable)
		}
		return []page{{path: p, canRot: f.Info.MIMEType != WEBP}}, nil
	case PDF:
		src := filepath.Join(sub, "doc.pdf")
		if err := os.WriteFile(src, f.Data, 0o600); err != nil {
			return nil, refuse(CodeUnavailable)
		}
		n := max(f.Info.Pages, 1)
		out := make([]page, n)
		for i := 1; i <= n; i++ {
			prefix := filepath.Join(sub, fmt.Sprintf("p%d", i))
			start := time.Now()
			pctx, cancel := context.WithTimeout(ctx, o.cfg.PageTimeout)
			_, err := o.exec(pctx, sub, o.cfg.Pdftoppm, []string{
				"-png", "-gray", "-singlefile", "-f", fmt.Sprint(i), "-l", fmt.Sprint(i),
				"-scale-to", fmt.Sprint(o.cfg.RenderLongSide), src, prefix}, nil)
			cancel()
			out[i-1] = page{path: prefix + ".png", renderMS: time.Since(start).Milliseconds(), canRot: true}
			if err != nil {
				if ctx.Err() != nil {
					return nil, refuse(CodeTooComplex)
				}
				if errors.Is(err, errUnavailable) {
					return nil, refuse(CodeUnavailable)
				}
				out[i-1].err = errRender
			}
		}
		// The original PDF is not needed once rendered.
		_ = os.Remove(src)
		return out, nil
	}
	return nil, refuse(CodeUnsupported)
}
