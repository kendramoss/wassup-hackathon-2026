package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

var unknownRequestField = regexp.MustCompile(`json: unknown field "([a-z][a-z0-9_]{0,63})"$`)

type privacyBuffer struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newPrivacyBuffer() *privacyBuffer       { return &privacyBuffer{header: make(http.Header)} }
func (b *privacyBuffer) Header() http.Header { return b.header }
func (b *privacyBuffer) WriteHeader(n int) {
	if b.status == 0 {
		b.status = n
	}
}
func (b *privacyBuffer) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = 200
	}
	if b.body.Len()+len(p) > 8<<20 {
		return 0, confidential.ErrInputTooLarge
	}
	return b.body.Write(p)
}
func (b *privacyBuffer) Flush() {}

func modelView(r *http.Request, p principal) bool {
	return confidential.ModelAudience(r.Context()) || p.HasKey || !p.signedIn()
}

// publicExampleRead is a signed-out browser reading a pinned example: public
// data from published rulings, shown to the person as written, never to a
// model or an API key.
func publicExampleRead(r *http.Request, p principal, v any) bool {
	if r.Method != http.MethodGet || confidential.ModelAudience(r.Context()) || p.HasKey || p.signedIn() {
		return false
	}
	m, ok := v.(map[string]any)
	pinned, _ := m["pinned"].(bool)
	return ok && pinned
}
func sensitiveResponsePath(path string) bool {
	for _, prefix := range []string{"/v1/cases", "/v1/products", "/v1/sources", "/v1/rulings", "/v1/rules", "/v1/rcep/", "/v1/usmca/", "/v1/atiga/", "/v1/akfta/", "/v1/acfta/", "/v1/adcvd/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// publicResponsePath is fixed public data built from published rulings (#1146).
func publicResponsePath(r *http.Request) bool {
	return r.Method == http.MethodGet && (r.URL.Path == "/v1/demos" || strings.HasPrefix(r.URL.Path, "/v1/demos/"))
}
func (a *api) privacyCheapResponses(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.d.Privacy == nil || publicResponsePath(r) || (!sensitiveResponsePath(r.URL.Path) && !confidential.ModelAudience(r.Context())) {
			h.ServeHTTP(w, r)
			return
		}
		streamRoute := r.Method == "POST" && (r.URL.Path == "/v1/cases/predict" || strings.HasSuffix(r.URL.Path, "/plan"))
		if streamRoute && wantsStream(r) {
			h.ServeHTTP(w, r)
			return
		}
		buf := newPrivacyBuffer()
		h.ServeHTTP(buf, r)
		if buf.header.Get("X-Unde-Privacy-View") != "" {
			copyPrivacyResponse(w, buf)
			return
		}
		a.flushPrivacyResponse(w, r, buf)
	})
}
func copyPrivacyResponse(w http.ResponseWriter, b *privacyBuffer) {
	for k, vs := range b.header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	if b.status == 0 {
		b.status = 200
	}
	w.WriteHeader(b.status)
	_, _ = w.Write(b.body.Bytes())
}
func (a *api) privacyHandlerOutput(w http.ResponseWriter, r *http.Request, h http.HandlerFunc) {
	buf := newPrivacyBuffer()
	progress := &privacyProgress{a: a, r: r, out: &privacyOnceWriter{ResponseWriter: w}, buf: buf}
	h(progress, r)
	if progress.streamed || strings.Contains(buf.header.Get("Content-Type"), "text/event-stream") {
		progress.Flush()
		return
	}
	if err := a.addDraftReference(r, buf); err != nil {
		a.fail(w, r, err)
		return
	}
	a.flushPrivacyResponse(w, r, buf)
}
func (a *api) flushPrivacyResponse(w http.ResponseWriter, r *http.Request, b *privacyBuffer) {
	if b.status >= 400 {
		for k, vs := range b.header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.Header().Set("X-Unde-Privacy-View", "model")
		var v map[string]any
		_ = json.Unmarshal(b.body.Bytes(), &v)
		code, _ := v["code"].(string)
		if code == "" && b.status == http.StatusNotFound {
			code = "not_found"
		} else if code == "" {
			code = "privacy_blocked"
		}
		msg := "the request could not be completed safely"
		var details any
		if m, _ := v["message"].(string); m == confidential.TabularPartyMessage || isPrivacyBlockMessage(m) {
			msg = m
		} else if f := unknownRequestField.FindStringSubmatch(m); f != nil && b.status == http.StatusBadRequest {
			msg = "unknown field " + strconv.Quote(f[1])
		} else if fixed, d := fixedErrorText(b.status, code, m); fixed != "" {
			msg = fixed
			if d != nil {
				details = d
			}
		}
		writeError(w, b.status, code, msg, details)
		return
	}
	if b.status == http.StatusNoContent {
		b.header.Set("X-Unde-Privacy-View", "model")
		copyPrivacyResponse(w, b)
		return
	}
	if strings.Contains(b.header.Get("Content-Type"), "text/event-stream") {
		if err := a.flushPrivacyStream(w, r, b); err != nil {
			a.fail(w, r, err)
		}
		return
	}
	var v any
	if json.Unmarshal(b.body.Bytes(), &v) != nil {
		mime := strings.Split(b.header.Get("Content-Type"), ";")[0]
		binary := mime == "application/pdf" || mime == "image/png" || mime == "image/jpeg" || mime == "image/webp"
		if binary && !modelView(r, a.principalOf(r)) && r.PathValue("id") != "" && strings.HasPrefix(r.URL.Path, "/v1/cases/") {
			_, end, err := a.privacyView(r, r.PathValue("id"))
			if err != nil {
				a.fail(w, r, err)
				return
			}
			defer end()
			b.header.Set("X-Unde-Privacy-View", "human")
			copyPrivacyResponse(w, b)
			return
		}
		writeError(w, 422, "privacy_blocked", "this response cannot be prepared safely", nil)
		return
	}
	clean, err := a.privacyResponseValue(r, v)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for k, vs := range b.header {
		if k != "Content-Length" {
			for _, value := range vs {
				w.Header().Add(k, value)
			}
		}
	}
	w.Header().Set("X-Unde-Privacy-View", "model")
	if !modelView(r, a.principalOf(r)) {
		w.Header().Set("X-Unde-Privacy-View", "human")
	}
	if b.status == 0 {
		b.status = 200
	}
	writeJSON(w, b.status, clean)
}

// listViewWorkers bounds the case views a list builds at once.
const listViewWorkers = 32

func (a *api) privacyResponseValue(r *http.Request, v any) (any, error) {
	if m, ok := v.(map[string]any); ok {
		for _, key := range []string{"cases", "rows"} {
			if cases, ok := m[key].([]any); ok {
				out := make(map[string]any, len(m))
				for k, x := range m {
					if k != key {
						out[k] = x
					}
				}
				cleanEnvelope, e := a.privacyResponseValue(r, out)
				if e != nil {
					return nil, e
				}
				views := make([]any, len(cases))
				errs := make([]error, len(cases))
				var wg sync.WaitGroup
				slots := make(chan struct{}, listViewWorkers)
				for i, row := range cases {
					wg.Add(1)
					slots <- struct{}{}
					go func(i int, row any) {
						defer func() { <-slots; wg.Done() }()
						views[i], errs[i] = a.privacyResponseValue(r.WithContext(txstore.WithReadMemo(withListRow(r.Context()))), row)
					}(i, row)
				}
				wg.Wait()
				rows := make([]any, 0, len(cases))
				for i, e := range errs {
					if e != nil {
						if status, _, _ := a.errorFor(r, e); status != http.StatusUnprocessableEntity && status != http.StatusNotFound {
							return nil, e
						}
						a.d.Logger.WarnContext(r.Context(), "list row without a safe view", "request_id", requestRef(r.Context()), "err", logsafe.Err(e))
						continue
					}
					rows = append(rows, views[i])
				}
				cleanEnvelope.(map[string]any)[key] = rows
				return cleanEnvelope, nil
			}
		}
	}
	current := r
	var end func()
	op, has := enforce.OperationFrom(r.Context())
	if has && !a.sameCaseRead(r, op) {
		if headers, ok := a.d.Cases.(store.PrivacyHeaders); ok {
			if _, e := workflow.MemoHeader(r.Context(), headers, op.Scope().Case); e == nil {
				var err error
				current, end, err = a.privacyView(r, op.Scope().Case)
				if err != nil {
					return nil, err
				}
				defer end()
				op, _ = enforce.OperationFrom(current.Context())
			}
		}
	}
	if !has {
		id := ""
		if m, ok := v.(map[string]any); ok {
			id, _ = m["case_id"].(string)
			if id == "" {
				id, _ = m["id"].(string)
			}
		}
		// Only a route with an {id} names a case in its path: /v1/cases/batch
		// and /v1/cases/predict do not, and reading "batch" as a case id
		// answered every batch with 404 after its products were checked.
		if id == "" && strings.HasPrefix(r.URL.Path, "/v1/cases/") {
			id = r.PathValue("id")
		}
		var err error
		if id != "" && strings.HasPrefix(r.URL.Path, "/v1/cases") {
			current, end, err = a.privacyView(r, id)
		} else {
			current, end, _, err = a.beginPrivacy(r, map[string]any{})
		}
		if err != nil {
			return nil, err
		}
		defer end()
		op, _ = enforce.OperationFrom(current.Context())
	}
	value := v
	model := modelView(r, a.principalOf(r)) && !publicExampleRead(r, a.principalOf(r), v)
	if model {
		value = withoutCapabilities(value)
	}
	clean, err := a.privacyPrepared(current.Context(), value)
	if err != nil {
		return nil, err
	}
	if !model {
		clean, err = a.d.Privacy.Service().RestoreValue(current.Context(), op.Principal(), op.Scope().Case, confidential.PurposeHuman, clean)
	}
	return clean, err
}

// sameCaseRead is a plain case read whose own operation, compiled for this
// case's current version, already covers its answer: a GET writes nothing,
// so a second view of the same case would compile the same vocabulary (#1259).
func (a *api) sameCaseRead(r *http.Request, op *enforce.Operation) bool {
	state := privacyStateOf(r.Context())
	return r.Method == http.MethodGet && r.Pattern == "GET /v1/cases/{id}" && state != nil && state.snapshot != nil && state.op == op && state.caseID == op.Scope().Case && op.Scope().Case == r.PathValue("id")
}
func withoutCapabilities(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, y := range x {
			key := strings.ToLower(k)
			switch key {
			case "case_access_key", "access_key", "token", "secret", "review_url", "review_path", "review_link", "declaration_path", "declaration_url", "declaration_link", "download_url", "original_url", "document_url", "authorization", "cookie":
				continue
			}
			out[k] = withoutCapabilities(y)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = withoutCapabilities(y)
		}
		return out
	default:
		return v
	}
}
func (a *api) flushPrivacyStream(w http.ResponseWriter, r *http.Request, b *privacyBuffer) error {
	var out bytes.Buffer
	for _, frame := range strings.Split(b.body.String(), "\n\n") {
		if strings.TrimSpace(frame) == "" {
			continue
		}
		event := "message"
		for _, line := range strings.Split(frame, "\n") {
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
			}
			if strings.HasPrefix(line, "data: ") {
				var v any
				if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &v) != nil {
					a.logStreamRefusal(r, event, "bad_json")
					return confidential.ErrAmbiguousEntity
				}
				clean, err := a.privacyResponseValue(r, v)
				if err != nil {
					a.logStreamRefusal(r, event, streamRefusalReason(err))
					return err
				}
				raw, _ := json.Marshal(clean)
				line = "data: " + string(raw)
			}
			out.WriteString(line)
			out.WriteByte('\n')
		}
		out.WriteByte('\n')
	}
	b.body = out
	b.header.Set("X-Unde-Privacy-View", "model")
	copyPrivacyResponse(w, b)
	return nil
}

// #1372: which event a streamed answer failed on and why, as fixed names, so
// a "could not safely prepare this result" can be traced. Nothing from the
// value is logged.
func (a *api) logStreamRefusal(r *http.Request, event, reason string) {
	if a.d.Logger == nil {
		return
	}
	switch event {
	case "stage", "done", "error", "message":
	default:
		event = "other"
	}
	a.d.Logger.WarnContext(r.Context(), "privacy stream value refused", "request_id", requestRef(r.Context()), "event", event, "privacy_reason", reason)
}

func streamRefusalReason(err error) string {
	switch {
	case errors.Is(err, confidential.ErrAmbiguousEntity):
		return "ambiguous_entity"
	case errors.Is(err, confidential.ErrInputTooLarge):
		return "too_large"
	case errors.Is(err, confidential.ErrDanglingRef):
		return "dangling_ref"
	case errors.Is(err, confidential.ErrUnknownToken):
		return "unknown_token"
	}
	return "other"
}
