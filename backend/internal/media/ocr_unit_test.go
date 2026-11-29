package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// scripted is a recording runner: it stands in for the native tools so that
// bounds, cleanup and error handling can be tested without them. Its TSV is
// SIMULATED OCR, not evidence that a real engine reads anything; the tests
// in ocr_real_test.go and the container test use the actual binaries.
type scripted struct {
	calls []runSpec
	tsv   func(s runSpec) ([]byte, error)
	dirs  []string
}

func (s *scripted) Run(ctx context.Context, sp runSpec) ([]byte, error) {
	s.calls = append(s.calls, sp)
	s.dirs = append(s.dirs, sp.Dir)
	if sp.Dir != "" {
		if _, err := os.Stat(sp.Dir); err != nil {
			return nil, fmt.Errorf("private directory missing: %w", err)
		}
	}
	if len(sp.Args) > 0 && sp.Args[0] == "--version" {
		return []byte("tesseract 5.3.0\n"), nil
	}
	if len(sp.Args) > 0 && sp.Args[0] == "--list-langs" {
		return []byte("List of available languages (2):\neng\nosd\n"), nil
	}
	if len(sp.Args) > 0 && sp.Args[0] == "-v" {
		return []byte("pdftoppm version 22.12.0\n"), nil
	}
	if sp.Path == "pdftoppm" {
		// "render": write the page image the real tool would
		prefix := sp.Args[len(sp.Args)-1]
		return nil, os.WriteFile(prefix+".png", []byte("\x89PNG\r\n\x1a\nrendered"), 0o600)
	}
	return s.tsv(sp)
}

func tsv(words ...[]any) []byte {
	var b strings.Builder
	b.WriteString("level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n")
	for _, w := range words {
		fmt.Fprintf(&b, "5\t1\t1\t1\t%d\t1\t%d\t%d\t%d\t%d\t%v\t%s\n", w[0], w[1], w[2], w[3], 20, w[4], w[5])
	}
	return []byte(b.String())
}

func newTest(t *testing.T, s *scripted) *OCR {
	t.Helper()
	o := &OCR{cfg: Config{TempDir: t.TempDir()}.withDefaults(), run: s, sem: make(chan struct{}, 2)}
	if err := o.probe(); err != nil {
		t.Fatal(err)
	}
	return o
}

func png1() Input {
	b := []byte("\x89PNG\r\n\x1a\nbody")
	return Input{Info: Info{MIMEType: PNG, Bytes: len(b), Width: 10, Height: 10}, Data: b}
}

func good() func(runSpec) ([]byte, error) {
	return func(runSpec) ([]byte, error) {
		return tsv(
			[]any{1, 10, 10, 20, 96, "Part"}, []any{1, 400, 10, 20, 95, "Country"},
			[]any{2, 10, 40, 20, 96, "Motor"}, []any{2, 400, 40, 20, 96, "Vietnam"},
			[]any{3, 10, 70, 20, 96, "Fan"},
		), nil
	}
}

func TestPrepareEmitsAlignedRowsWithExplicitBlank(t *testing.T) {
	s := &scripted{tsv: good()}
	p, err := newTest(t, s).Prepare(context.Background(), []Input{png1()})
	if err != nil {
		t.Fatal(err)
	}
	want := "L1: Part | Country\nL2: Motor | Vietnam\nL3: Fan | (blank)"
	if !strings.Contains(p.Text, want) {
		t.Fatalf("layout lost the row/blank association:\n%s", p.Text)
	}
	if len(p.Unreadable) != 0 || len(p.Pages) != 1 || !p.Pages[0].Readable {
		t.Fatalf("unexpected coverage: %+v", p)
	}
}

func TestLowConfidenceWordsAreMarkedNotGuessed(t *testing.T) {
	s := &scripted{tsv: func(runSpec) ([]byte, error) {
		return tsv(
			[]any{1, 10, 10, 20, 96, "Part"}, []any{1, 400, 10, 20, 95, "Country"},
			[]any{2, 10, 40, 20, 96, "Motor"}, []any{2, 400, 40, 20, 41, "Vietnom"},
			[]any{3, 10, 70, 20, 96, "Fan"}, []any{3, 400, 70, 20, 96, "China"},
			[]any{4, 10, 100, 20, 96, "Cord"}, []any{4, 400, 100, 20, 96, "Spain"},
		), nil
	}}
	p, err := newTest(t, s).Prepare(context.Background(), []Input{png1()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.Text, "Vietnom") || !strings.Contains(p.Text, "Motor | [unclear]") {
		t.Fatalf("a low-confidence reading was passed on as text:\n%s", p.Text)
	}
	if len(p.Unreadable) != 1 || p.Unreadable[0].File != 1 || !strings.Contains(p.Unreadable[0].What, "row 2") {
		t.Fatalf("coverage loss was not reported: %+v", p.Unreadable)
	}
}

func TestUnreadablePageRefusesWithoutRawFallback(t *testing.T) {
	for name, fn := range map[string]func(runSpec) ([]byte, error){
		"empty": func(runSpec) ([]byte, error) { return tsv(), nil },
		"noise": func(runSpec) ([]byte, error) {
			return tsv([]any{1, 1, 1, 20, 30, "xq"}, []any{1, 200, 1, 20, 22, "vv"}, []any{2, 1, 30, 20, 35, "zz"}, []any{2, 99, 30, 20, 12, "k"}), nil
		},
		"too many unclear": func(runSpec) ([]byte, error) {
			return tsv([]any{1, 1, 1, 20, 95, "a1"}, []any{1, 99, 1, 20, 95, "b2"}, []any{1, 200, 1, 20, 95, "c3"},
				[]any{2, 1, 30, 20, 50, "q"}, []any{2, 99, 30, 20, 50, "r"}, []any{2, 200, 30, 20, 50, "s"}), nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &scripted{tsv: fn}
			_, err := newTest(t, s).Prepare(context.Background(), []Input{png1()})
			var pe *PrepareError
			if !errors.As(err, &pe) || pe.Code != CodeUnreadable || !errors.Is(err, ErrRejected) {
				t.Fatalf("err = %v", err)
			}
			if strings.Contains(err.Error(), "xq") {
				t.Fatalf("refusal leaked text: %v", err)
			}
		})
	}
}

func TestOnePageLostIsCoverageLossNotSuccessSilence(t *testing.T) {
	n := 0
	s := &scripted{tsv: func(runSpec) ([]byte, error) {
		n++
		if n == 2 {
			return tsv(), nil
		}
		return good()(runSpec{})
	}}
	pdf := Input{Info: Info{MIMEType: PDF, Bytes: 8, Pages: 2}, Data: []byte("%PDF-1.4")}
	p, err := newTest(t, s).Prepare(context.Background(), []Input{pdf})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Unreadable) != 1 || p.Unreadable[0].Page != 2 || !strings.Contains(p.Text, "PAGE 1") || strings.Contains(p.Text, "PAGE 2") {
		t.Fatalf("page loss not reported: %+v\n%s", p.Unreadable, p.Text)
	}
}

func TestTemporaryFilesAreRemovedOnEveryExit(t *testing.T) {
	for name, fn := range map[string]func(runSpec) ([]byte, error){
		"success":  good(),
		"failure":  func(runSpec) ([]byte, error) { return nil, errors.New("tool failed") },
		"timeout":  func(runSpec) ([]byte, error) { return nil, context.DeadlineExceeded },
		"unusable": func(runSpec) ([]byte, error) { return tsv(), nil },
	} {
		t.Run(name, func(t *testing.T) {
			s := &scripted{tsv: fn}
			o := newTest(t, s)
			pdf := Input{Info: Info{MIMEType: PDF, Bytes: 8, Pages: 2}, Data: []byte("%PDF-1.4 SECRETBODY")}
			_, _ = o.Prepare(context.Background(), []Input{pdf, png1()})
			ents, err := os.ReadDir(o.cfg.TempDir)
			if err != nil || len(ents) != 0 {
				t.Fatalf("temporary files left behind: %v %v", ents, err)
			}
		})
	}
}

func TestToolsRunWithFixedArgumentsAndNoUserText(t *testing.T) {
	s := &scripted{tsv: good()}
	o := newTest(t, s)
	_, err := o.Prepare(context.Background(), []Input{png1()})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range s.calls {
		for _, a := range c.Args {
			if strings.ContainsAny(a, ";&|$`\n") {
				t.Errorf("argument with shell syntax: %q", a)
			}
		}
		if c.MaxStdout <= 0 || c.MaxStdout > 64<<20 {
			t.Errorf("unbounded output for %v", c.Args)
		}
	}
}

func TestToolFailureRefusalCarriesNoToolMessage(t *testing.T) {
	s := &scripted{tsv: func(runSpec) ([]byte, error) { return nil, errors.New("segfault in /private/path/secret.png") }}
	_, err := newTest(t, s).Prepare(context.Background(), []Input{png1()})
	var pe *PrepareError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(pe.PublicMessage(), "secret") {
		t.Fatalf("tool text leaked: %v", err)
	}
}

func TestTotalTimeoutRefuses(t *testing.T) {
	s := &scripted{tsv: func(runSpec) ([]byte, error) { return nil, context.DeadlineExceeded }}
	o := newTest(t, s)
	o.cfg.TotalTimeout = 50 * time.Millisecond
	pdf := Input{Info: Info{MIMEType: PDF, Bytes: 8, Pages: 1}, Data: []byte("%PDF-1.4")}
	start := time.Now()
	_, err := o.Prepare(context.Background(), []Input{pdf})
	var pe *PrepareError
	if !errors.As(err, &pe) || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
}

func TestUnavailableToolsRefuseAtStartup(t *testing.T) {
	if _, err := NewOCR(Config{Tesseract: "/nonexistent/tesseract", Pdftoppm: "/nonexistent/pdftoppm", TempDir: t.TempDir()}); err == nil {
		t.Fatal("missing tools were accepted")
	} else {
		var pe *PrepareError
		if !errors.As(err, &pe) || pe.Code != CodeUnavailable || errors.Is(err, ErrRejected) {
			t.Fatalf("err = %v", err)
		}
	}
}

func TestOutputLimitStopsATool(t *testing.T) {
	_, err := execRunner{}.Run(context.Background(), runSpec{Path: "/bin/sh", Args: []string{"-c", "yes"}, Dir: t.TempDir(), MaxStdout: 4096})
	if !errors.Is(err, errOutputLimit) {
		t.Fatalf("err = %v", err)
	}
}

func TestTimeoutKillsToolAndItsChildren(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := execRunner{}.Run(ctx, runSpec{Path: "/bin/sh", Args: []string{"-c", "sleep 30 & sleep 30"}, Dir: t.TempDir(), MaxStdout: 1024})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
}

func TestToolDisappearingAtRuntimeIsUnavailableNotUnreadable(t *testing.T) {
	s := &scripted{tsv: func(runSpec) ([]byte, error) { return nil, errUnavailable }}
	_, err := newTest(t, s).Prepare(context.Background(), []Input{png1()})
	var pe *PrepareError
	if !errors.As(err, &pe) || pe.Code != CodeUnavailable || pe.PublicStatus() != 503 {
		t.Fatalf("err = %v", err)
	}
}

func punctPage(tok string, conf int, width int) func(runSpec) ([]byte, error) {
	return func(runSpec) ([]byte, error) {
		return tsv(
			[]any{1, 10, 10, 60, 96, "Credit"}, []any{1, 80, 10, 60, 96, "amount"}, []any{1, 150, 10, 60, 96, "USD"},
			[]any{1, 220, 10, width, conf, tok}, []any{1, 230 + width, 10, 60, 96, "5.00"},
		), nil
	}
}

// Value-bearing punctuation that OCR is unsure of must surface as uncertain
// text and a coverage entry, never disappear into a confident value.
func TestLowConfidenceValuePunctuationIsMarkedNotDropped(t *testing.T) {
	for _, tok := range []string{"-", "—", "–", "+", ".", ",", "%", "/", ":", "(", ")", "±", "$", "~"} {
		t.Run(tok, func(t *testing.T) {
			p, err := newTest(t, &scripted{tsv: punctPage(tok, 60, 20)}).Prepare(context.Background(), []Input{png1()})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p.Text, "USD 5.00") || !strings.Contains(p.Text, "USD [unclear] 5.00") {
				t.Fatalf("%q vanished into a confident value:\n%s", tok, p.Text)
			}
			if len(p.Unreadable) != 1 || !strings.Contains(p.Unreadable[0].What, "row 1") {
				t.Fatalf("no coverage entry for the uncertain row: %+v", p.Unreadable)
			}
		})
	}
}

func TestConfidentValuePunctuationIsKeptExactly(t *testing.T) {
	for _, tok := range []string{"-", "—", "+", "%", "/", "±"} {
		p, err := newTest(t, &scripted{tsv: punctPage(tok, 92, 20)}).Prepare(context.Background(), []Input{png1()})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.Text, "USD "+tok+" 5.00") || len(p.Unreadable) != 0 {
			t.Errorf("%q altered:\n%s %+v", tok, p.Text, p.Unreadable)
		}
	}
}

func TestSplitDecimalAndRangeSeparatorsAreNotInvented(t *testing.T) {
	s := &scripted{tsv: func(runSpec) ([]byte, error) {
		return tsv(
			[]any{1, 10, 10, 60, 96, "Rate"}, []any{1, 80, 10, 60, 96, "of"}, []any{1, 150, 10, 60, 96, "duty"},
			[]any{1, 220, 10, 30, 96, "5"}, []any{1, 260, 10, 10, 55, "."}, []any{1, 280, 10, 30, 96, "00"},
			[]any{2, 10, 40, 60, 96, "Range"}, []any{2, 80, 40, 40, 96, "10"}, []any{2, 130, 40, 20, 50, "-"}, []any{2, 160, 40, 40, 96, "20"},
		), nil
	}}
	p, err := newTest(t, s).Prepare(context.Background(), []Input{png1()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.Text, "5 00") && !strings.Contains(p.Text, "5 [unclear] 00") || strings.Contains(p.Text, "10 20") {
		t.Fatalf("a separator was removed:\n%s", p.Text)
	}
	if !strings.Contains(p.Text, "5 [unclear] 00") || !strings.Contains(p.Text, "10 [unclear] 20") || len(p.Unreadable) != 2 {
		t.Fatalf("uncertain separators not marked:\n%s %+v", p.Text, p.Unreadable)
	}
}

// Grid and border artefacts are still dropped: they carry no value.
func TestTableRuleArtefactsAreStillDropped(t *testing.T) {
	for name, tok := range map[string]struct {
		text  string
		width int
	}{
		"vertical bar": {"|", 20}, "underscores": {"_____", 100}, "dash run": {"-----", 100}, "wide thin dash": {"—", 160},
		"equals rule": {"=====", 100}, "broken bar": {"¦", 20},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := newTest(t, &scripted{tsv: punctPage(tok.text, 35, tok.width)}).Prepare(context.Background(), []Input{png1()})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p.Text, "[unclear]") || tok.text != "|" && strings.Contains(p.Text, tok.text) || len(p.Unreadable) != 0 {
				t.Fatalf("a rule artefact was kept or flagged:\n%s %+v", p.Text, p.Unreadable)
			}
		})
	}
}
