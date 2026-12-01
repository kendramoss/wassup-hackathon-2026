package media_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// These tests exercise ONLY the driver that the mandatory image gate uses
// against the production /server. They run against owned in-process HTTP
// fixtures and a fake container CLI script. They are NOT proof that the real
// image starts or that the real server behaves: that evidence is the
// TestBuiltBackendImageReadsPrintedDocuments subtest "production /server"
// running in CI against the image built there.

const fixtureAdmin = "fixture-admin-0123456789abcdef"
const fixturePrivacyKey = "Zml4dHVyZS1wcml2YWN5LWtleS1mb3ItZHJpdmVyLXRlc3Rz"

type appFixture struct {
	t     *testing.T
	fault string
	mu    sync.Mutex
	keys  map[string]bool
	srcs  map[string]string
	files map[string]bool
	polls int
	// notReady is how many health polls fail before the fixture is ready.
	notReady int
}

func newAppFixture(t *testing.T, fault string) (*appFixture, *httptest.Server) {
	t.Helper()
	f := &appFixture{t: t, fault: fault, keys: map[string]bool{}, srcs: map[string]string{}, files: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", f.health)
	mux.HandleFunc("POST /v1/admin/api-keys", f.issue)
	mux.HandleFunc("POST /v1/sources", f.upload)
	mux.HandleFunc("POST /v1/cases/predict", f.predict)
	mux.HandleFunc("GET /v1/cases/{id}", f.getCase)
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "0"}, &mcp.ServerOptions{Instructions: "Automatic privacy protection is on. fixture"})
	if fault == "no-privacy-instructions" {
		mcpServer = mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "0"}, nil)
	}
	type in struct {
		SourceID string `json:"source_id"`
		Date     string `json:"date,omitempty"`
	}
	mcp.AddTool(mcpServer, &mcp.Tool{Name: "predict_origin", Description: "fixture predict"}, func(ctx context.Context, req *mcp.CallToolRequest, a in) (*mcp.CallToolResult, map[string]any, error) {
		f.mu.Lock()
		owner := f.srcs[a.SourceID]
		f.mu.Unlock()
		key := req.Extra.Header.Get("X-API-Key")
		if owner == "" || owner != key {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "not found"}}}, nil, nil
		}
		f.mu.Lock()
		isFile := f.files[a.SourceID]
		f.mu.Unlock()
		out := f.caseBody()
		if isFile {
			out = f.fileCaseBody()
		}
		text := "Likely origin: China. Case id: case_fixture1."
		if fault == "mcp-text-leak" {
			text += " " + appPlantedName
		}
		if fault == "mcp-struct-leak" {
			out["facts"] = "Contact: " + appPlantedEmail
		}
		if fault == "mcp-error" {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "boom"}}}, nil, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, out, nil
	})
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, nil))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *appFixture) caseBody() map[string]any {
	body := map[string]any{
		"id":           "case_fixture1",
		"facts":        "Contact: [PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa] at [EMAIL_bbbbbbbbbbbbbbbbbbbbbbbbbb]. Heat gun assembled in Thailand from a Thai housing and heating element and a Chinese motor, fan and circuit board.",
		"llm_provider": "fake",
		"prediction":   map[string]any{"origin_country": "China", "confidence": 0.5},
		"triage":       map[string]any{"route": "needs_review"},
	}
	switch f.fault {
	case "route-auto":
		body["triage"] = map[string]any{"route": "auto"}
	case "facts-lost":
		body["facts"] = "Contact: [PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]."
	}
	return body
}

// fileCaseBody is the case a faithful server makes from an uploaded document:
// owned tokens in place of the party cells and every readable fact kept.
func (f *appFixture) fileCaseBody() map[string]any {
	facts := "=== FILE 1 SHEET 1 ===\nL4: Housing | Injection moulding | [COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa] | [PERSON_bbbbbbbbbbbbbbbbbbbbbbbbbb] | Vietnam | 8467.21.0030 | 4\n" +
		"L5: Gearbox | CNC machining | [COMPANY_cccccccccccccccccccccccccc] | [PERSON_dddddddddddddddddddddddddd] | China | 8483.40.5010 | 12\n" +
		"L8: Fan | 9 | [COMPANY_cccccccccccccccccccccccccc] | FOB\n" +
		"=== FILE 2 PAGE 1 ===\nL3: 1 | Motor housing | Moulding | [COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa] | Vietnam\nL4: 2 | Gearbox | Machining | China\nL5: 3 | Battery pack | Assembly | (blank)\n"
	body := map[string]any{
		"id":           "case_fixture2",
		"facts":        facts,
		"llm_provider": "fake",
		"prediction":   map[string]any{"origin_country": "China", "confidence": 0.5},
		"triage":       map[string]any{"route": "needs_review"},
	}
	switch f.fault {
	case "file-leak":
		body["facts"] = facts + "Supplier " + appFileSupplier
	case "file-facts-lost":
		body["facts"] = "=== FILE 1 SHEET 1 ===\nL4: Housing | [COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa] | [PERSON_bbbbbbbbbbbbbbbbbbbbbbbbbb]\n"
	case "file-untokenized":
		body["facts"] = strings.ReplaceAll(strings.ReplaceAll(facts, "[COMPANY_", "[ORDER_"), "[PERSON_", "[ORDER_")
	}
	return body
}

func (f *appFixture) health(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.polls++
	n := f.polls
	f.mu.Unlock()
	if n <= f.notReady {
		http.Error(w, "starting", http.StatusServiceUnavailable)
		return
	}
	provider := "fake"
	if f.fault == "vertex" {
		provider = "vertex"
	}
	body := map[string]any{"status": "ok", "llm_provider": provider}
	status := 200
	if r.URL.Query().Get("deep") == "1" {
		checks := map[string]any{"case_store": map[string]any{"ok": true}, "model": map[string]any{"ok": true}, "privacy": map[string]any{"ok": true}}
		if f.fault == "deep-degraded" {
			checks["privacy"] = map[string]any{"ok": false}
			body["status"], status = "degraded", 503
		}
		body["checks"] = checks
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (f *appFixture) issue(w http.ResponseWriter, r *http.Request) {
	if f.fault != "admin-open" && r.Header.Get("X-Admin-Token") != fixtureAdmin {
		http.Error(w, `{"code":"forbidden"}`, http.StatusForbidden)
		return
	}
	f.mu.Lock()
	key := fmt.Sprintf("op_fixturekey_%02d_0123456789", len(f.keys))
	f.keys[key] = true
	f.mu.Unlock()
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"key": key, "api_key": map[string]any{"id": "id" + key}})
}

func (f *appFixture) upload(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("X-API-Key")
	f.mu.Lock()
	ok := f.keys[key]
	f.mu.Unlock()
	if !ok && f.fault != "upload-open" {
		http.Error(w, `{"code":"unauthorized"}`, http.StatusUnauthorized)
		return
	}
	if f.fault == "file-refused" && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		http.Error(w, `{"code":"unsupported"}`, http.StatusUnsupportedMediaType)
		return
	}
	id := "src_" + strings.Repeat("ab", 20)
	if f.fault == "short-source-id" {
		id = "src_1"
	}
	f.mu.Lock()
	f.srcs[id] = key
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		id2 := "src_" + strings.Repeat("cd", 20)
		f.srcs[id2], f.files[id2] = key, true
		id = id2
	}
	f.mu.Unlock()
	w.Header().Set("X-Unde-Privacy-View", "model")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"source_id": id, "expires_at": "2099-01-01T00:00:00Z"})
}

func (f *appFixture) predict(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SourceID string `json:"source_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	f.mu.Lock()
	owner := f.srcs[in.SourceID]
	f.mu.Unlock()
	if owner != r.Header.Get("X-API-Key") && f.fault != "foreign-key-ok" {
		http.Error(w, `{"code":"privacy_blocked"}`, http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusCreated)
	f.mu.Lock()
	isFile := f.files[in.SourceID]
	f.mu.Unlock()
	if isFile {
		_ = json.NewEncoder(w).Encode(f.fileCaseBody())
		return
	}
	_ = json.NewEncoder(w).Encode(f.caseBody())
}

func (f *appFixture) getCase(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	ok := f.keys[r.Header.Get("X-API-Key")]
	f.mu.Unlock()
	id := r.PathValue("id")
	if !ok || (id != "case_fixture1" && id != "case_fixture2") {
		http.Error(w, `{"code":"not_found"}`, http.StatusNotFound)
		return
	}
	if f.fault != "no-model-view" {
		w.Header().Set("X-Unde-Privacy-View", "model")
	}
	body := f.caseBody()
	if id == "case_fixture2" {
		body = f.fileCaseBody()
	}
	if f.fault == "case-leak" {
		body["facts"] = "Contact: " + appPlantedName
	}
	_ = json.NewEncoder(w).Encode(body)
}

func fixtureTarget(srv *httptest.Server) appTarget {
	return appTarget{Base: srv.URL, Admin: fixtureAdmin, Secrets: []string{fixtureAdmin, fixturePrivacyKey}}
}

func TestAppDriverPassesAgainstAFaithfulFixture(t *testing.T) {
	_, srv := newAppFixture(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var steps []string
	err := driveApp(ctx, fixtureTarget(srv), func(f string, a ...any) { steps = append(steps, fmt.Sprintf(f, a...)) })
	if err != nil {
		t.Fatalf("faithful fixture rejected: %v", err)
	}
	for _, want := range []string{"health", "admin", "upload", "mcp", "case", "deep"} {
		if !slices.ContainsFunc(steps, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("flow never reported step %q: %v", want, steps)
		}
	}
}

func TestAppDriverRejectsEveryBrokenGuarantee(t *testing.T) {
	cases := map[string]string{
		"vertex":                  "fake provider",
		"deep-degraded":           "deep health",
		"admin-open":              "admin",
		"upload-open":             "unauthenticated upload",
		"short-source-id":         "source id",
		"mcp-text-leak":           "model-facing",
		"mcp-struct-leak":         "model-facing",
		"mcp-error":               "predict_origin",
		"no-privacy-instructions": "privacy",
		"foreign-key-ok":          "another key",
		"no-model-view":           "model view",
		"case-leak":               "saved case",
		"route-auto":              "route",
		"facts-lost":              "legal facts",
		"file-refused":            "authenticated upload",
		"file-leak":               "planted identity",
		"file-facts-lost":         "readable fact",
		"file-untokenized":        "owned token",
	}
	for fault, want := range cases {
		t.Run(fault, func(t *testing.T) {
			_, srv := newAppFixture(t, fault)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			tg := fixtureTarget(srv)
			err := driveApp(ctx, tg, func(string, ...any) {})
			if err == nil {
				t.Fatalf("%s: broken guarantee accepted", fault)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(want)) {
				t.Errorf("%s: error %q does not name %q", fault, err, want)
			}
			for _, s := range append(tg.Secrets, appPlantedName, appPlantedEmail, "op_fixturekey") {
				if strings.Contains(err.Error(), s) {
					t.Errorf("%s: error text carries a secret or planted value", fault)
				}
			}
		})
	}
}

func TestAppDriverNeverLogsCredentialsOrPlantedIdentity(t *testing.T) {
	_, srv := newAppFixture(t, "")
	var all strings.Builder
	tg := fixtureTarget(srv)
	if err := driveApp(context.Background(), tg, func(f string, a ...any) { fmt.Fprintf(&all, f+"\n", a...) }); err != nil {
		t.Fatal(err)
	}
	for _, s := range append(tg.Secrets, appPlantedName, appPlantedEmail, "op_fixturekey") {
		if strings.Contains(all.String(), s) {
			t.Fatalf("driver log carries %q", s)
		}
	}
}

func TestWaitAppReadyPollsThenSucceeds(t *testing.T) {
	f, srv := newAppFixture(t, "")
	f.notReady = 2
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := waitAppReady(ctx, srv.URL, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if f.polls < 3 {
		t.Fatalf("only %d polls", f.polls)
	}
}

func TestWaitAppReadyStopsWhenContainerDied(t *testing.T) {
	f, srv := newAppFixture(t, "")
	f.notReady = 1000
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	died := errors.New("container exited")
	err := waitAppReady(ctx, srv.URL, func() error { return died })
	if !errors.Is(err, died) {
		t.Fatalf("liveness failure not surfaced: %v", err)
	}
}

func TestWaitAppReadyIsBoundedByItsContext(t *testing.T) {
	f, srv := newAppFixture(t, "")
	f.notReady = 1000
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := waitAppReady(ctx, srv.URL, func() error { return nil }); err == nil {
		t.Fatal("never-ready server reported ready")
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("startup wait was not bounded")
	}
}

func TestAppRunArgsKeepTheProductionEntrypointAndLimits(t *testing.T) {
	args := appRunArgs("localhost/unde-backend-ocr-test:1", "unde-app-smoke-1")
	joined := " " + strings.Join(args, " ") + " "
	for _, want := range []string{
		" run ", " -d ", " --name unde-app-smoke-1 ", " --read-only ", " --tmpfs /tmp:rw,nosuid,nodev,size=128m ",
		" --memory 2g ", " --pids-limit 256 ", " --cap-drop ALL ", " --security-opt no-new-privileges ",
		" --network bridge ", " -p 127.0.0.1::8080 ", " --user 65532:65532 ", " -e LLM_PROVIDER=fake ", " -e CASES_STORE=memory ",
		" -e API_KEYS=on ", " -e PRIVACY_KEY ", " -e ADMIN_TOKEN ", " -e PORT=8080 ",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("run args lack %q: %v", want, args)
		}
	}
	if args[len(args)-1] != "localhost/unde-backend-ocr-test:1" {
		t.Errorf("the image tag must be the last argument: %v", args)
	}
	for _, banned := range []string{"--entrypoint", "--privileged", "-v ", "--mount", "--network host", "--pid host", "--ipc", "--volume", "0.0.0.0", "GOOGLE_", "JAPAN_LITELLM", "LLM_PROVIDER=vertex", "--env-file", "--rm"} {
		if strings.Contains(joined, banned) {
			t.Errorf("run args contain %q: %v", banned, args)
		}
	}
	for _, a := range args {
		if strings.HasPrefix(a, "PRIVACY_KEY=") || strings.HasPrefix(a, "ADMIN_TOKEN=") {
			t.Errorf("a secret value is on the command line: %q", a)
		}
	}
}

func TestNewAppSecretsAreFreshAndLongEnough(t *testing.T) {
	a, err := newAppSecrets()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newAppSecrets()
	if a.PrivacyKey == b.PrivacyKey || a.Admin == b.Admin {
		t.Fatal("secrets repeat")
	}
	if len(a.Admin) < 32 || len(a.PrivacyKey) < 44 {
		t.Fatalf("secrets too short: %d %d", len(a.Admin), len(a.PrivacyKey))
	}
}

func TestRedactForLogRemovesSecretsAndPlantedIdentity(t *testing.T) {
	in := []byte("a " + fixtureAdmin + " b " + fixturePrivacyKey + " c " + appPlantedName + " d " + appPlantedEmail + " ok")
	out := string(redactForLog(in, []string{fixtureAdmin, fixturePrivacyKey}))
	for _, s := range []string{fixtureAdmin, fixturePrivacyKey, appPlantedName, appPlantedEmail} {
		if strings.Contains(out, s) {
			t.Fatalf("not redacted: %q in %q", s, out)
		}
	}
	if !strings.Contains(out, "ok") {
		t.Fatal("harmless text lost")
	}
}

// writeFakeContainerCLI installs a script that records its calls and never
// starts anything. The PATH of the tests that use it contains only that
// directory, so there is no way to reach a real engine.
func writeFakeContainerCLI(t *testing.T, port string, extra string) (cli, calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls.log")
	cli = filepath.Join(dir, "fake-engine")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$UNDE_FAKE_CALLS"
if [ -n "$PRIVACY_KEY" ]; then printf 'env PRIVACY_KEY=set\n' >> "$UNDE_FAKE_CALLS"; fi
if [ -n "$ADMIN_TOKEN" ]; then printf 'env ADMIN_TOKEN=set\n' >> "$UNDE_FAKE_CALLS"; fi
case "$1" in
  run) printf 'fakecontainerid0123456789\n' ;;
  port) printf '` + port + `\n' ;;
  inspect) printf 'running|0\n' ;;
  logs) printf 'listening on 8080\n' ;;
  rm) printf 'fakecontainerid0123456789\n' ;;
esac
` + extra + `
exit 0
`
	if err := os.WriteFile(cli, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("UNDE_FAKE_CALLS", calls)
	return cli, calls
}

func readCalls(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestStartAppContainerUsesOwnedIDsAndOnlyOwnedCLICommands(t *testing.T) {
	_, srv := newAppFixture(t, "")
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	cli, calls := writeFakeContainerCLI(t, "127.0.0.1:"+port, "")
	secrets := appSecrets{PrivacyKey: fixturePrivacyKey, Admin: fixtureAdmin}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := startAppContainer(ctx, cli, "localhost/unde-backend-ocr-test:42", secrets, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "fakecontainerid0123456789" || c.Base != "http://127.0.0.1:"+port {
		t.Fatalf("ownership or address lost: %+v", c)
	}
	if err := c.Alive(ctx); err != nil {
		t.Fatalf("running container reported dead: %v", err)
	}
	if logs, err := c.Logs(ctx); err != nil || !strings.Contains(string(logs), "listening") {
		t.Fatalf("logs %q %v", logs, err)
	}
	c.Remove()
	got := readCalls(t, calls)
	var subs []string
	for _, line := range got {
		if strings.HasPrefix(line, "env ") {
			continue
		}
		subs = append(subs, strings.Fields(line)[0])
	}
	for _, s := range subs {
		if !slices.Contains([]string{"run", "port", "inspect", "logs", "rm"}, s) {
			t.Errorf("driver issued unowned CLI command %q (%v)", s, got)
		}
	}
	text := strings.Join(got, "\n")
	if !strings.Contains(text, "rm -f fakecontainerid0123456789") {
		t.Errorf("cleanup did not remove by the owned container ID:\n%s", text)
	}
	if !strings.Contains(text, "env PRIVACY_KEY=set") || !strings.Contains(text, "env ADMIN_TOKEN=set") {
		t.Errorf("secrets did not reach the CLI through its environment:\n%s", text)
	}
	if strings.Contains(text, fixturePrivacyKey) || strings.Contains(text, fixtureAdmin) {
		t.Errorf("secret value reached the CLI command line:\n%s", text)
	}
	for _, banned := range []string{"prune", "system", "machine", "volume", "network rm", "rmi", "kill", "stop"} {
		if strings.Contains(text, banned) {
			t.Errorf("driver used %q:\n%s", banned, text)
		}
	}
}

func TestStartAppContainerRefusesNonLoopbackAddress(t *testing.T) {
	cli, _ := writeFakeContainerCLI(t, "0.0.0.0:4000", "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := startAppContainer(ctx, cli, "localhost/x:1", appSecrets{PrivacyKey: fixturePrivacyKey, Admin: fixtureAdmin}, func(string, ...any) {})
	if err == nil {
		t.Fatal("externally reachable bind accepted")
	}
	if c == nil || c.ID == "" {
		t.Fatal("a started container must still be returned so it can be removed")
	}
}

func TestStartAppContainerFailureStillReturnsNothingToLeak(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "fake-engine")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\nprintf 'denied' >&2\nexit 125\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	c, err := startAppContainer(context.Background(), cli, "localhost/x:1", appSecrets{PrivacyKey: fixturePrivacyKey, Admin: fixtureAdmin}, func(string, ...any) {})
	if err == nil || c != nil {
		t.Fatalf("failed run must report an error and no container: %v %v", c, err)
	}
	if !strings.Contains(err.Error(), "exit 125") {
		t.Fatalf("exit status not retained: %v", err)
	}
}

func TestExitStatusReportsRealCodes(t *testing.T) {
	if exitStatus(nil) != 0 {
		t.Fatal("nil is exit 0")
	}
	dir := t.TempDir()
	sh := filepath.Join(dir, "x")
	_ = os.WriteFile(sh, []byte("#!/bin/sh\nexit 7\n"), 0o700)
	if got := exitStatus(exec.Command(sh).Run()); got != 7 {
		t.Fatalf("exit %d", got)
	}
}
