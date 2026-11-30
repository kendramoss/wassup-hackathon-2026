package media_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xuri/excelize/v2"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media/mediatest"
)

// Production /server smoke inside the image built by the existing gate.
//
// The container runs the image's own ENTRYPOINT (/server), as UID 65532 with a
// read-only root, a tmpfs, memory and pid limits, no capabilities and
// no-new-privileges. The only network exposure is one loopback-published port
// on the default bridge so this host-side Go driver can reach it. The server
// gets the explicit fake provider, in-memory case and API-key stores, a
// dedicated random privacy key and a random admin token: no cloud, project,
// model or gateway credential of any kind is passed in.
//
// The driver walks the real sockets: startup, plain health (the fake provider
// is confirmed BEFORE any prediction), admin-issued ephemeral API key,
// authenticated opaque source upload, MCP initialize + predict_origin by
// source_id, saved-case GET, and deep health. It does not exercise Google
// sign-in, human restore, export, plan or chat.

const (
	appPlantedName  = "Tarquin Oddleigh"
	appPlantedEmail = "person@example.test"
	appSourceFacts  = "Contact: " + appPlantedName + " at " + appPlantedEmail + ". Heat gun assembled in Thailand from a Thai housing and heating element and a Chinese motor, fan and circuit board."
	appContainerTCP = "8080"
)

var appSourceIDShape = regexp.MustCompile(`^src_[0-9a-f]{40}$`)

// Private values planted in the uploaded FILES (a printed PDF with Supplier and
// Contact columns, a CSV and a workbook). They must not appear in any answer,
// MCP channel, saved case or server log.
const (
	appFileSupplier = "Zephyrine Holdings Ltd"
	appFileVendor   = "Brightwater Quillfeather"
	appFileContact  = "Mara Lindqvist"
	appFileNotes    = "Wendell Quillfeather"
)

func appPlantedValues() []string {
	return []string{appPlantedName, "Tarquin", "Oddleigh", appPlantedEmail, appFileSupplier, "Zephyrine", appFileVendor, "Quillfeather", appFileContact, "Lindqvist"}
}

type appSecrets struct{ PrivacyKey, Admin string }

func newAppSecrets() (appSecrets, error) {
	k := make([]byte, 48)
	a := make([]byte, 24)
	if _, err := rand.Read(k); err != nil {
		return appSecrets{}, err
	}
	if _, err := rand.Read(a); err != nil {
		return appSecrets{}, err
	}
	return appSecrets{PrivacyKey: base64.StdEncoding.EncodeToString(k), Admin: hex.EncodeToString(a)}, nil
}

func exitStatus(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// appRunArgs is the whole `run` command line after the engine name. Secret
// values never appear in it: -e NAME takes the value from the CLI's own
// environment (see startAppContainer).
func appRunArgs(tag, name string) []string {
	return []string{
		"run", "-d", "--name", name, "--label", "unde.test=app-smoke",
		"--read-only", "--tmpfs", "/tmp:rw,nosuid,nodev,size=128m",
		"--memory", "2g", "--pids-limit", "256",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--network", "bridge", "-p", "127.0.0.1::" + appContainerTCP,
		"--user", "65532:65532",
		"-e", "PORT=" + appContainerTCP,
		"-e", "LLM_PROVIDER=fake",
		"-e", "CASES_STORE=memory",
		"-e", "API_KEYS=on",
		"-e", "VERIFIER_CACHE_STORE=off",
		"-e", "VERIFIER_SEARCH=local",
		"-e", "PRIVACY_KEY",
		"-e", "ADMIN_TOKEN",
		tag,
	}
}

type appContainer struct {
	Engine, ID, Name, Base string
}

func (c *appContainer) cmd(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, c.Engine, args...)
}

// Alive fails when the owned container is no longer running. It reads only the
// state fields, never the environment.
func (c *appContainer) Alive(ctx context.Context) error {
	out, err := c.cmd(ctx, "inspect", "--format", "{{.State.Status}}|{{.State.ExitCode}}", c.ID).Output()
	if err != nil {
		return fmt.Errorf("container state unreadable (exit %d)", exitStatus(err))
	}
	if state := strings.TrimSpace(string(out)); !strings.HasPrefix(state, "running|") {
		return fmt.Errorf("container is not running: %s", state)
	}
	return nil
}

func (c *appContainer) Logs(ctx context.Context) ([]byte, error) {
	out, err := c.cmd(ctx, "logs", c.ID).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("logs (exit %d)", exitStatus(err))
	}
	return out, nil
}

// Remove deletes only this test's container by its own ID.
func (c *appContainer) Remove() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = c.cmd(ctx, "rm", "-f", c.ID).Run()
}

// startAppContainer starts the production image detached and resolves its
// loopback port. When the container started but its address is unusable it is
// still returned, so the caller can remove it.
func startAppContainer(ctx context.Context, engine, tag string, secrets appSecrets, logf func(string, ...any)) (*appContainer, error) {
	name := fmt.Sprintf("unde-app-smoke-%d", time.Now().UnixNano())
	cmd := exec.CommandContext(ctx, engine, appRunArgs(tag, name)...)
	cmd.Env = append(os.Environ(), "PRIVACY_KEY="+secrets.PrivacyKey, "ADMIN_TOKEN="+secrets.Admin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	logf("container run: exit=%d", exitStatus(err))
	if err != nil {
		return nil, fmt.Errorf("container run failed (exit %d): %s", exitStatus(err), tail(redactForLog(stderr.Bytes(), []string{secrets.PrivacyKey, secrets.Admin}), 1500))
	}
	lines := strings.Fields(stdout.String())
	if len(lines) == 0 {
		return nil, errors.New("container run printed no container id")
	}
	c := &appContainer{Engine: engine, ID: lines[len(lines)-1], Name: name}
	logf("container id=%s name=%s", c.ID, c.Name)
	out, err := c.cmd(ctx, "port", c.ID, appContainerTCP+"/tcp").Output()
	logf("container port: exit=%d", exitStatus(err))
	if err != nil {
		return c, fmt.Errorf("published port unreadable (exit %d)", exitStatus(err))
	}
	for _, line := range strings.Split(string(out), "\n") {
		if addr := strings.TrimSpace(line); strings.HasPrefix(addr, "127.0.0.1:") {
			c.Base = "http://" + addr
			logf("container address: %s", addr)
			return c, nil
		}
	}
	return c, errors.New("no loopback-only published port: refusing an externally reachable bind")
}

// redactForLog removes credentials and the planted identity from text that is
// about to be printed.
func redactForLog(b []byte, secrets []string) []byte {
	for _, s := range append(append([]string{}, secrets...), appPlantedValues()...) {
		if s != "" {
			b = bytes.ReplaceAll(b, []byte(s), []byte("[redacted]"))
		}
	}
	return b
}

// leakKind names what a text carries, never the value itself.
func leakKind(b []byte, secrets []string) string {
	for _, s := range secrets {
		if s != "" && bytes.Contains(b, []byte(s)) {
			return "a credential"
		}
	}
	low := bytes.ToLower(b)
	for _, p := range appPlantedValues() {
		if bytes.Contains(low, bytes.ToLower([]byte(p))) {
			return "the planted identity"
		}
	}
	return ""
}

// waitAppReady polls plain /health until it answers 200, the context ends, or
// the liveness check reports the container gone.
func waitAppReady(ctx context.Context, base string, alive func() error) error {
	client := &http.Client{Timeout: 3 * time.Second}
	for {
		if err := alive(); err != nil {
			return fmt.Errorf("server container stopped before it became ready: %w", err)
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/health", nil)
		if resp, err := client.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("server not ready before the startup deadline: %w", ctx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
}

type appTarget struct {
	Base, Admin string
	// Secrets are values that must never appear in anything received or logged.
	Secrets []string
}

type appHTTP struct {
	client *http.Client
	base   string
}

func (h appHTTP) do(ctx context.Context, method, path string, headers map[string]string, body string) (int, http.Header, []byte, error) {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, h.base+path, rd)
	if err != nil {
		return 0, nil, nil, err
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("%s %s: request failed", method, strings.SplitN(path, "?", 2)[0])
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, resp.Header, b, nil
}

type headerRoundTripper struct {
	key  string
	next http.RoundTripper
}

func (h headerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-API-Key", h.key)
	return h.next.RoundTrip(r)
}

// checkCaseBody asserts the saved-case/prediction shape both the MCP result and
// the GET return: the legal and manufacturing facts survive, identity does not,
// and the fake engine's constant answer is routed to review.
func checkCaseBody(label string, raw []byte, secrets []string) (id string, err error) {
	if k := leakKind(raw, secrets); k != "" {
		return "", fmt.Errorf("%s carries %s", label, k)
	}
	var body struct {
		ID         string `json:"id"`
		Facts      string `json:"facts"`
		Provider   string `json:"llm_provider"`
		Prediction struct {
			Origin string `json:"origin_country"`
		} `json:"prediction"`
		Triage struct {
			Route string `json:"route"`
		} `json:"triage"`
	}
	if json.Unmarshal(raw, &body) != nil || body.ID == "" {
		return "", fmt.Errorf("%s is not a case", label)
	}
	if body.Provider != "" && body.Provider != "fake" {
		return "", fmt.Errorf("%s was not made by the fake provider", label)
	}
	facts := strings.ToLower(body.Facts)
	if !strings.Contains(body.Facts, "[PERSON_") || !strings.Contains(facts, "thailand") || !strings.Contains(facts, "chinese motor") {
		return "", fmt.Errorf("%s lost its legal facts or its identity tokens", label)
	}
	if body.Prediction.Origin == "" {
		return "", fmt.Errorf("%s has no prediction", label)
	}
	if body.Triage.Route != "needs_review" {
		return "", fmt.Errorf("%s has an unexpected route %q", label, body.Triage.Route)
	}
	return body.ID, nil
}

// appFile is one real document uploaded to /v1/sources as multipart. keep is
// what must still be readable in the saved case; the private values in
// appPlantedValues must not be.
type appFile struct {
	label, name, mime string
	data              []byte
	keep              []string
}

// appSourceFiles builds the real documents the production image must prepare:
// a printed PDF table (read by the image's own tesseract and poppler), a CSV
// with a title row, blank lines and a restated second table, and a workbook.
func appSourceFiles() ([]appFile, error) {
	pdf := mediatest.TablePDF("Cordless drill supplier costs", []mediatest.Table{
		{Header: mediatest.Row{"Item", "Part", "Process", "Supplier", "Contact", "Country"}, ColX: []float64{40, 80, 190, 290, 420, 520}, Rows: []mediatest.Row{
			{"1", "Motor housing", "Moulding", appFileSupplier, appPlantedName, "Vietnam"},
			{"2", "Gearbox", "Machining", appFileVendor, appFileContact, "China"},
			{"3", "Battery pack", "Assembly", appFileSupplier, appPlantedName, ""},
		}},
	}, 10)
	rows := [][]string{
		{"Cordless drill sourcing"}, {},
		{"Part", "Process", "Supplier", "Contact", "Country", "HTS", "Qty"},
		{"Housing", "Injection moulding", appFileSupplier, appPlantedName, "Vietnam", "8467.21.0030", "4"},
		{"Gearbox", "CNC machining", appFileVendor, appFileContact, "China", "8483.40.5010", "12"},
		{},
		{"Part", "Lead time days", "Vendor", "Incoterm"},
		{"Fan", "9", appFileNotes, "FOB"},
	}
	var csv strings.Builder
	for _, r := range rows {
		csv.WriteString(strings.Join(r, ",") + "\n")
	}
	f := excelize.NewFile()
	for i, r := range rows {
		if len(r) == 0 {
			continue
		}
		cells := make([]any, len(r))
		for j, c := range r {
			cells[j] = c
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("Sheet1", cell, &cells); err != nil {
			return nil, err
		}
	}
	xb, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	// The restated table's Incoterm column (FOB) sits where Contact was, so it
	// is tokenized with that protected column: a documented fact loss, not
	// asserted as kept.
	sheetKeep := []string{"Injection moulding", "CNC machining", "Vietnam", "China", "8467.21.0030", "8483.40.5010", "| 12", "| 9 |"}
	return []appFile{
		{"printed PDF", "costs.pdf", "application/pdf", pdf, []string{"Vietnam", "China", "Moulding", "Machining", "Assembly", "(blank)"}},
		{"CSV", "bom.csv", "text/csv", []byte(csv.String()), sheetKeep},
		{"workbook", "bom.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", xb.Bytes(), sheetKeep},
	}, nil
}

// doMultipart posts one file as multipart/form-data.
func (h appHTTP) doMultipart(ctx context.Context, path string, headers map[string]string, f appFile) (int, []byte, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="file"; filename=%q`, f.name)},
		"Content-Type":        {f.mime},
	})
	if err != nil {
		return 0, nil, err
	}
	_, _ = part.Write(f.data)
	if err := mw.Close(); err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", h.base+path, &buf)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("POST %s: request failed", path)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, b, nil
}

// checkSourceCaseBody asserts a case made from an uploaded FILE: no planted
// private value anywhere, the readable manufacturing facts kept, and owned
// tokens where the party cells were.
func checkSourceCaseBody(label string, raw []byte, secrets []string, keep []string) (string, error) {
	if k := leakKind(raw, secrets); k != "" {
		return "", fmt.Errorf("%s carries %s", label, k)
	}
	var body struct {
		ID         string `json:"id"`
		Facts      string `json:"facts"`
		Provider   string `json:"llm_provider"`
		Prediction struct {
			Origin string `json:"origin_country"`
		} `json:"prediction"`
	}
	if json.Unmarshal(raw, &body) != nil || body.ID == "" {
		return "", fmt.Errorf("%s is not a case", label)
	}
	if body.Provider != "" && body.Provider != "fake" {
		return "", fmt.Errorf("%s was not made by the fake provider", label)
	}
	for _, k := range keep {
		if !strings.Contains(body.Facts, k) {
			return "", fmt.Errorf("%s lost the readable fact %q", label, k)
		}
	}
	if !strings.Contains(body.Facts, "[COMPANY_") || !strings.Contains(body.Facts, "[PERSON_") {
		return "", fmt.Errorf("%s has no owned token where the party cells were", label)
	}
	if body.Prediction.Origin == "" {
		return "", fmt.Errorf("%s has no prediction", label)
	}
	return body.ID, nil
}

// driveSourceFile uploads one real document and follows the same guarantees as
// the JSON source: authentication, a foreign key's refusal, MCP prediction by
// source_id, the saved case in the model view. The image's fake provider does
// not prove the final provider bytes; the in-process httpapi tests do.
func driveSourceFile(ctx context.Context, h appHTTP, cs *mcp.ClientSession, keyA, keyB string, secrets []string, f appFile, logf func(string, ...any)) error {
	code, _, err := h.doMultipart(ctx, "/v1/sources", nil, f)
	if err != nil {
		return err
	}
	if code != 401 && code != 403 {
		return fmt.Errorf("%s: unauthenticated upload answered %d, want 401", f.label, code)
	}
	code, body, err := h.doMultipart(ctx, "/v1/sources", map[string]string{"X-API-Key": keyA}, f)
	if err != nil {
		return err
	}
	var src struct {
		ID string `json:"source_id"`
	}
	if code != 201 || json.Unmarshal(body, &src) != nil {
		return fmt.Errorf("%s: authenticated upload answered %d", f.label, code)
	}
	if !appSourceIDShape.MatchString(src.ID) {
		return fmt.Errorf("%s: upload returned a source id that is not an opaque reference", f.label)
	}
	if k := leakKind(body, secrets); k != "" {
		return fmt.Errorf("%s: upload response carries %s", f.label, k)
	}
	code, _, body, err = h.do(ctx, "POST", "/v1/cases/predict", map[string]string{"X-API-Key": keyB}, `{"source_id":"`+src.ID+`","date":"2026-01-01"}`)
	if err != nil {
		return err
	}
	if code < 400 || code >= 500 {
		return fmt.Errorf("%s: another key could use the source (status %d)", f.label, code)
	}
	if k := leakKind(body, secrets); k != "" {
		return fmt.Errorf("%s: the refusal for another key carries %s", f.label, k)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "predict_origin", Arguments: map[string]any{"source_id": src.ID, "date": "2026-01-01"}})
	if err != nil {
		return fmt.Errorf("%s: mcp predict_origin call failed", f.label)
	}
	if res.IsError {
		return fmt.Errorf("%s: mcp predict_origin failed for the source owner", f.label)
	}
	var text bytes.Buffer
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text + "\n")
		}
	}
	if k := leakKind(text.Bytes(), secrets); k != "" {
		return fmt.Errorf("%s: mcp text channel carries %s", f.label, k)
	}
	structured, _ := json.Marshal(res.StructuredContent)
	caseID, err := checkSourceCaseBody(f.label+" predict_origin result", structured, secrets, f.keep)
	if err != nil {
		return err
	}
	code, hdr, body, err := h.do(ctx, "GET", "/v1/cases/"+caseID, map[string]string{"X-API-Key": keyA}, "")
	if err != nil {
		return err
	}
	if code != 200 || hdr.Get("X-Unde-Privacy-View") != "model" {
		return fmt.Errorf("%s: saved case read answered %d or was not in the model view", f.label, code)
	}
	if _, err := checkSourceCaseBody(f.label+" saved case", body, secrets, f.keep); err != nil {
		return err
	}
	logf("file %s: authenticated upload, foreign key refused, mcp text and structured output and saved case carry no planted value and keep the readable facts", f.label)
	return nil
}

// driveApp runs the whole real-socket flow against tg and returns the first
// broken guarantee. Its errors and logs never carry a credential or the planted
// identity.
func driveApp(ctx context.Context, tg appTarget, logf func(string, ...any)) error {
	h := appHTTP{client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, base: tg.Base}
	secrets := append([]string{}, tg.Secrets...)
	admin := map[string]string{"X-Admin-Token": tg.Admin}

	code, _, body, err := h.do(ctx, "GET", "/health", nil, "")
	if err != nil {
		return err
	}
	var health struct {
		Status   string `json:"status"`
		Provider string `json:"llm_provider"`
	}
	if code != 200 || json.Unmarshal(body, &health) != nil || health.Status != "ok" || health.Provider != "fake" {
		return fmt.Errorf("health: fake provider not confirmed before prediction (status %d)", code)
	}
	logf("health: fake provider confirmed by the running server")

	for name, hdr := range map[string]map[string]string{"no token": nil, "wrong token": {"X-Admin-Token": "wrong-" + tg.Admin}} {
		code, _, _, err = h.do(ctx, "POST", "/v1/admin/api-keys", hdr, `{"name":"smoke-denied","daily_quota":5}`)
		if err != nil {
			return err
		}
		if code != 403 {
			return fmt.Errorf("admin key issuance with %s answered %d, want 403", name, code)
		}
	}
	logf("admin: key issuance refused without the admin token")

	issue := func(name string) (string, error) {
		code, _, body, err := h.do(ctx, "POST", "/v1/admin/api-keys", admin, `{"name":"`+name+`","daily_quota":100}`)
		if err != nil {
			return "", err
		}
		var out struct {
			Key string `json:"key"`
		}
		if code != 201 || json.Unmarshal(body, &out) != nil || len(out.Key) < 16 {
			return "", fmt.Errorf("admin key issuance answered %d without a key", code)
		}
		secrets = append(secrets, out.Key)
		return out.Key, nil
	}
	keyA, err := issue("smoke-owner")
	if err != nil {
		return err
	}
	keyB, err := issue("smoke-other")
	if err != nil {
		return err
	}
	logf("admin: two ephemeral API keys issued")

	upload, _ := json.Marshal(map[string]any{"facts": appSourceFacts, "date": "2026-01-01"})
	code, _, _, err = h.do(ctx, "POST", "/v1/sources", nil, string(upload))
	if err != nil {
		return err
	}
	if code != 401 && code != 403 {
		return fmt.Errorf("unauthenticated upload answered %d, want 401", code)
	}
	code, _, body, err = h.do(ctx, "POST", "/v1/sources", map[string]string{"X-API-Key": keyA}, string(upload))
	if err != nil {
		return err
	}
	var src struct {
		ID string `json:"source_id"`
	}
	if code != 201 || json.Unmarshal(body, &src) != nil {
		return fmt.Errorf("authenticated upload answered %d", code)
	}
	if !appSourceIDShape.MatchString(src.ID) {
		return errors.New("upload returned a source id that is not an opaque reference")
	}
	if k := leakKind(body, secrets); k != "" {
		return fmt.Errorf("upload response carries %s", k)
	}
	logf("upload: unauthenticated refused, authenticated source stored as an opaque id")

	code, _, body, err = h.do(ctx, "POST", "/v1/cases/predict", map[string]string{"X-API-Key": keyB}, `{"source_id":"`+src.ID+`","date":"2026-01-01"}`)
	if err != nil {
		return err
	}
	if code < 400 || code >= 500 {
		return fmt.Errorf("another key could use the source (status %d)", code)
	}
	if k := leakKind(body, secrets); k != "" {
		return fmt.Errorf("the refusal for another key carries %s", k)
	}
	logf("upload: another key cannot use the source (status %d)", code)

	client := mcp.NewClient(&mcp.Implementation{Name: "origin-image-smoke", Version: "0"}, nil)
	hc := &http.Client{Timeout: 60 * time.Second, Transport: headerRoundTripper{key: keyA, next: http.DefaultTransport}}
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: tg.Base + "/mcp", HTTPClient: hc, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return errors.New("mcp initialize failed")
	}
	defer cs.Close()
	init := cs.InitializeResult()
	if init == nil || !strings.Contains(init.Instructions, "Automatic privacy protection is on") {
		return errors.New("mcp initialize did not state that privacy protection is on")
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "predict_origin", Arguments: map[string]any{"source_id": src.ID, "date": "2026-01-01"}})
	if err != nil {
		return errors.New("mcp predict_origin call failed")
	}
	var modelFacing bytes.Buffer
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			modelFacing.WriteString(tc.Text + "\n")
		}
	}
	structured, _ := json.Marshal(res.StructuredContent)
	modelFacing.Write(structured)
	if k := leakKind(modelFacing.Bytes(), secrets); k != "" {
		return fmt.Errorf("model-facing output carries %s", k)
	}
	if res.IsError {
		return errors.New("mcp predict_origin failed for the source owner")
	}
	caseID, err := checkCaseBody("predict_origin result", structured, secrets)
	if err != nil {
		return err
	}
	logf("mcp: initialize and predict_origin(source_id) answered; text and structured output carry no planted identity")

	code, hdr, body, err := h.do(ctx, "GET", "/v1/cases/"+caseID, map[string]string{"X-API-Key": keyA}, "")
	if err != nil {
		return err
	}
	if code != 200 {
		return fmt.Errorf("saved case read answered %d", code)
	}
	if hdr.Get("X-Unde-Privacy-View") != "model" {
		return errors.New("saved case was not served in the model view")
	}
	if _, err = checkCaseBody("saved case", body, secrets); err != nil {
		return err
	}
	logf("case: saved case served in the model view with legal facts and no identity")

	files, err := appSourceFiles()
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := driveSourceFile(ctx, h, cs, keyA, keyB, secrets, f, logf); err != nil {
			return err
		}
	}

	code, _, body, err = h.do(ctx, "GET", "/health?deep=1", admin, "")
	if err != nil {
		return err
	}
	var deep struct {
		Status   string                       `json:"status"`
		Provider string                       `json:"llm_provider"`
		Checks   map[string]struct{ OK bool } `json:"checks"`
	}
	if json.Unmarshal(body, &deep) != nil || code != 200 || deep.Status != "ok" || deep.Provider != "fake" {
		return fmt.Errorf("deep health answered %d", code)
	}
	for _, name := range []string{"case_store", "model", "privacy"} {
		if c, ok := deep.Checks[name]; !ok || !c.OK {
			return fmt.Errorf("deep health check %q is not ok", name)
		}
	}
	logf("deep: fake model probe, case store and privacy runtime are healthy")
	return nil
}

// runProductionServerSmoke starts the already built image's /server and drives
// it over real sockets. Everything it creates is one container, removed by ID.
func runProductionServerSmoke(t *testing.T, engine, tag string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	secrets, err := newAppSecrets()
	if err != nil {
		t.Fatal(err)
	}
	logf := func(f string, a ...any) { t.Helper(); t.Logf("app smoke: "+f, a...) }
	all := []string{secrets.PrivacyKey, secrets.Admin}
	c, err := startAppContainer(ctx, engine, tag, secrets, logf)
	if c != nil {
		t.Cleanup(func() {
			lctx, lcancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer lcancel()
			logs, lerr := c.Logs(lctx)
			if k := leakKind(logs, all); k != "" {
				t.Errorf("the server's own logs carry %s", k)
			}
			t.Logf("app smoke: server container %s logs (%d bytes, lerr=%v, redacted):\n%s", c.ID, len(logs), lerr, redactForLog(logs, all))
			c.Remove()
			t.Logf("app smoke: container %s removed by id", c.ID)
		})
	}
	if err != nil {
		t.Fatalf("the production image's /server did not start: %v", err)
	}
	sctx, scancel := context.WithTimeout(ctx, 60*time.Second)
	defer scancel()
	if err := waitAppReady(sctx, c.Base, func() error { return c.Alive(ctx) }); err != nil {
		t.Fatalf("the production image's /server is not serving: %v", err)
	}
	logf("server is serving on loopback")
	if err := driveApp(ctx, appTarget{Base: c.Base, Admin: secrets.Admin, Secrets: all}, logf); err != nil {
		t.Fatalf("the production /server flow failed: %v", err)
	}
}
