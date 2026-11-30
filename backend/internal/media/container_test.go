package media_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media/mediatest"
)

// TestBuiltBackendImageReadsPrintedDocuments builds the ACTUAL backend
// Dockerfile and runs its own /ocrcheck (the server's OCR code) inside it,
// as the image's non-root user, with no network, a read-only root, a memory
// limit and a pids limit. It never calls a model or any cloud service.
//
// Prerequisites (the existing CI backend job, ubuntu-latest, has them): a
// docker or podman CLI with a running engine, and outbound access to the
// Debian snapshot archive during the build. With no engine the test is
// skipped on a developer machine and FAILS when CI=true, so CI cannot pass
// without proving the image. UNDE_SKIP_CONTAINER_TEST=1 skips it locally
// when an engine exists but a quick run is wanted (never set it in CI).
func TestBuiltBackendImageReadsPrintedDocuments(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	if os.Getenv("UNDE_SKIP_CONTAINER_TEST") == "1" && os.Getenv("CI") != "true" {
		t.Skip("UNDE_SKIP_CONTAINER_TEST=1")
	}
	engine := ""
	candidates := []string{"docker", "podman"}
	if e := os.Getenv("UNDE_CONTAINER_ENGINE"); e != "" && os.Getenv("CI") != "true" {
		candidates = []string{e} // a local CLI wrapper; ignored in CI
	}
	for _, e := range candidates {
		if p, err := exec.LookPath(e); err == nil && engineWorks(p) {
			engine = p
			break
		}
	}
	if engine == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("CI has no working docker/podman engine; the backend image cannot be validated")
		}
		t.Skip("no working docker/podman engine on this machine: runtime NOT validated here")
	}
	backend, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	tag := fmt.Sprintf("localhost/unde-backend-ocr-test:%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	// The build context is a copy of the backend sources the image uses (no
	// local binaries, no VCS data), made under /tmp where every engine can
	// reach it: a podman machine on macOS cannot read arbitrary host paths.
	buildDir := copyBuildContext(t, backend)
	build := exec.CommandContext(ctx, engine, "build", "-t", tag, "-f", "Dockerfile", ".")
	build.Dir = buildDir
	out, err := build.CombinedOutput()
	t.Logf("backend image build: tag=%s exit=%d bytes=%d\n%s", tag, exitStatus(err), len(out), out)
	if err != nil {
		t.Fatalf("the backend image does not build (exit %d): %v", exitStatus(err), err)
	}
	t.Cleanup(func() { _ = exec.Command(engine, "rmi", "-f", tag).Run() })

	inspect, err := exec.Command(engine, "image", "inspect", "--format", "{{.Config.User}}|{{json .Config.Entrypoint}}", tag).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(inspect)); got != `65532:65532|["/server"]` {
		t.Fatalf("image runs as %q (want non-root 65532:65532, entrypoint /server)", got)
	}

	run := func(t *testing.T, doc []byte) (struct {
		OK         bool   `json:"ok"`
		Error      string `json:"error"`
		Code       string `json:"code"`
		UID        int    `json:"uid"`
		Text       string `json:"text"`
		Unreadable []any  `json:"unreadable"`
		Engine     struct{ Tesseract, Poppler, Lang string }
		StartupMS  int64 `json:"startup_ms"`
		PrepareMS  int64 `json:"prepare_ms"`
	}, int) {
		t.Helper()
		var res struct {
			OK         bool   `json:"ok"`
			Error      string `json:"error"`
			Code       string `json:"code"`
			UID        int    `json:"uid"`
			Text       string `json:"text"`
			Unreadable []any  `json:"unreadable"`
			Engine     struct{ Tesseract, Poppler, Lang string }
			StartupMS  int64 `json:"startup_ms"`
			PrepareMS  int64 `json:"prepare_ms"`
		}
		rctx, rcancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer rcancel()
		cmd := exec.CommandContext(rctx, engine, "run", "--rm", "-i", "--network", "none", "--read-only",
			"--tmpfs", "/tmp:rw,nosuid,nodev,size=128m", "--memory", "1g", "--pids-limit", "256",
			"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--entrypoint", "/ocrcheck", tag)
		cmd.Stdin = bytes.NewReader(doc)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("container run: %v %s", err, errb.String())
		}
		if jerr := json.Unmarshal(out.Bytes(), &res); jerr != nil {
			t.Fatalf("no result from the image (exit %d): %v\nstdout=%s\nstderr=%s", code, jerr, tail(out.Bytes(), 500), tail(errb.Bytes(), 500))
		}
		return res, code
	}

	t.Run("printed PDF with hidden layers", func(t *testing.T) {
		pdf := mediatest.BOMPDF(mediatest.Options{Hidden: true})
		start := time.Now()
		res, code := run(t, pdf)
		t.Logf("container wall=%v startup=%dms prepare=%dms engine=%+v", time.Since(start).Round(time.Millisecond), res.StartupMS, res.PrepareMS, res.Engine)
		if code != 0 || !res.OK {
			t.Fatalf("exit %d: %+v", code, res)
		}
		if res.UID != 65532 {
			t.Errorf("ran as uid %d", res.UID)
		}
		if !strings.HasPrefix(res.Engine.Tesseract, "5.3") || !strings.HasPrefix(res.Engine.Poppler, "22.12") || res.Engine.Lang != "eng" {
			t.Errorf("unexpected pinned engine %+v", res.Engine)
		}
		for _, want := range []string{"3 | Battery pack | 1 | (blank) | P3 | 9.80", "2 | Gearbox assembly | 1 | China | P2 | 5.15", "HTS 8467.21.0030"} {
			if !strings.Contains(res.Text, want) {
				t.Errorf("missing %q in container OCR output:\n%s", want, res.Text)
			}
		}
		for _, m := range []string{mediatest.HiddenText, mediatest.WhiteText, mediatest.OffLayerText, mediatest.MetaMarker, mediatest.AttachMarker} {
			if strings.Contains(res.Text, m) {
				t.Errorf("hidden content %s reached the container's prepared text", m)
			}
		}
		r := scoreText(res.Text)
		t.Logf("container body cells exact=%d/%d flagged=%d spacing-only=%d wrong=%d", r.hit, r.total, r.unclear, r.spacing, r.wrong)
		if r.wrong > 0 {
			t.Errorf("silent misreads in the container:\n%s", res.Text)
		}
	})

	// The image's own tesseract/poppler on a printed table with Supplier and
	// Contact columns (the layout the /v1/sources smoke below relies on). Words
	// the image fails to read fail this subtest: it never skips.
	t.Run("printed party-column table", func(t *testing.T) {
		files, err := appSourceFiles()
		if err != nil {
			t.Fatal(err)
		}
		res, code := run(t, files[0].data)
		if code != 0 || !res.OK {
			t.Fatalf("exit %d: %+v", code, res)
		}
		for _, want := range []string{"Item | Part | Process | Supplier | Contact | Country", "Moulding | " + appFileSupplier + " | " + appPlantedName + " | Vietnam", "Machining | " + appFileVendor + " | " + appFileContact + " | China", "Assembly | " + appFileSupplier + " | " + appPlantedName + " | (blank)"} {
			if !strings.Contains(res.Text, want) {
				t.Errorf("the image did not read %q:\n%s", want, res.Text)
			}
		}
	})

	t.Run("scanned image and a rotated scan", func(t *testing.T) {
		pngBytes, err := os.ReadFile("testdata/bom150.png")
		if err != nil {
			t.Fatal(err)
		}
		g, _, err := image.Decode(bytes.NewReader(pngBytes))
		if err != nil {
			t.Fatal(err)
		}
		grey := mediatest.Grey(g)
		for name, doc := range map[string][]byte{"png": pngBytes, "rotated 90": mediatest.PNG(mediatest.Rotate(grey, 90)), "image-only pdf": mediatest.ImagePDF(grey)} {
			res, code := run(t, doc)
			if code != 0 || !res.OK {
				t.Errorf("%s: exit %d: %s %s", name, code, res.Code, res.Error)
				continue
			}
			t.Logf("%s: prepare=%dms", name, res.PrepareMS)
			if !strings.Contains(res.Text, "3 | Battery pack | 1 | (blank) | P3 | 9.80") {
				t.Errorf("%s lost the blank-country row:\n%s", name, res.Text)
			}
		}
	})

	// WebP is decoded by the image's own Leptonica. Either outcome is safe,
	// so the only requirement is: a read must keep the blank-country row and
	// a refusal must be the typed unreadable code. The result is logged as a
	// measurement, not asserted as support.
	t.Run("webp upright and rotated", func(t *testing.T) {
		for name, file := range map[string]string{"upright": "testdata/bom150.webp", "rotated 90": "testdata/bom150-rot90.webp"} {
			doc, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			res, code := run(t, doc)
			switch {
			case code == 0 && res.OK:
				t.Logf("webp %s: read in %dms", name, res.PrepareMS)
				if !strings.Contains(res.Text, "3 | Battery pack | 1 | (blank) | P3 | 9.80") {
					t.Errorf("webp %s read but lost the blank-country row:\n%s", name, res.Text)
				}
			case code == 4 && res.Code == string(media.CodeUnreadable):
				t.Logf("webp %s: refused unreadable_media in %dms (safe)", name, res.PrepareMS)
			default:
				t.Errorf("webp %s: exit %d %s %s", name, code, res.Code, res.Error)
			}
		}
	})

	t.Run("blank page is refused", func(t *testing.T) {
		blank := mediatest.PNG(image.NewGray(image.Rect(0, 0, 800, 600)))
		res, code := run(t, blank)
		if code != 4 || res.OK || res.Code != string(media.CodeUnreadable) {
			t.Fatalf("exit %d %+v", code, res)
		}
	})

	// The same built image, its real /server entrypoint, over loopback sockets
	// (container_app_driver_test.go). /ocrcheck above is not server proof.
	t.Run("production /server over loopback sockets", func(t *testing.T) {
		runProductionServerSmoke(t, engine, tag)
	})
}

func copyBuildContext(t *testing.T, backend string) string {
	t.Helper()
	parent := ""
	if st, err := os.Stat("/tmp"); err == nil && st.IsDir() {
		parent = "/tmp"
	}
	dir, err := os.MkdirTemp(parent, "unde-ctx-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	for _, name := range []string{"Dockerfile", "go.mod", "go.sum", "cmd", "internal", "data", "testdata"} {
		src := filepath.Join(backend, name)
		err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(backend, p)
			dst := filepath.Join(dir, rel)
			switch {
			case info.IsDir():
				return os.MkdirAll(dst, 0o755)
			case info.Mode().IsRegular():
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				return os.WriteFile(dst, b, 0o644)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("copying %s into the build context: %v", name, err)
		}
	}
	return dir
}

func engineWorks(path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, "info").Run() == nil
}

func tail(b []byte, n int) string {
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return string(b)
}
