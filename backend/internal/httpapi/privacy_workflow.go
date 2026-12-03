package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/teams"
)

func (a *api) privacyRecheck(r *http.Request, c *store.Case, save bool) error {
	if a.d.Privacy == nil {
		return a.recheck(r.Context(), c, save)
	}
	child := r.Clone(context.WithValue(r.Context(), privacyStateKey{}, (*privacyState)(nil)))
	u := *r.URL
	u.Path = "/v1/cases/" + c.ID + "/watch"
	child.URL = &u
	child.Method = "POST"
	child.Pattern = "POST /v1/cases/{id}/watch"
	child.SetPathValue("id", c.ID)
	next, end, _, err := a.beginPrivacy(child, map[string]any{})
	if err != nil {
		return err
	}
	defer end()
	state := privacyStateOf(next.Context())
	if state == nil || state.snapshot == nil {
		return confidential.ErrDenied
	}
	*c = *state.snapshot
	return a.recheck(next.Context(), c, save)
}

func (a *api) privacyView(r *http.Request, id string) (*http.Request, func(), error) {
	copy := r.Clone(context.WithValue(r.Context(), privacyStateKey{}, (*privacyState)(nil)))
	u := *r.URL
	u.Path = "/v1/cases/" + id
	copy.URL = &u
	copy.Method = "GET"
	copy.Pattern = "GET /v1/cases/{id}"
	copy.SetPathValue("id", id)
	next, end, _, err := a.beginPrivacy(copy, map[string]any{})
	return next, end, err
}

func privacyContext(contexts []context.Context) context.Context {
	if len(contexts) > 0 && contexts[0] != nil {
		return contexts[0]
	}
	return context.Background()
}

// Authority identities use already-opaque server owner/workspace/key IDs, not
// private party names. They must survive privacy encryption-key rotation.
func privacyPrincipal(tenant, subject string) confidential.Principal {
	t := sha256.Sum256([]byte("tenant.v1\x00" + tenant))
	s := sha256.Sum256([]byte("subject.v1\x00" + subject))
	return confidential.Principal{Tenant: "tn_" + hex.EncodeToString(t[:]), Subject: "su_" + hex.EncodeToString(s[:])}
}

type privacyStateKey struct{}
type privacyState struct {
	caseID   string
	snapshot *store.Case
	op       *enforce.Operation
}

func privacyCaseID(r *http.Request) string {
	if s := privacyStateOf(r.Context()); s != nil && s.snapshot == nil {
		return s.caseID
	}
	return newCaseID()
}

func privacyStateOf(ctx context.Context) *privacyState {
	s, _ := ctx.Value(privacyStateKey{}).(*privacyState)
	return s
}
func (a *api) privacyGroups() []string {
	set := map[string]bool{}
	for _, tm := range a.d.Templates {
		for _, g := range tm.Groups {
			set[g.ID] = true
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// statelessHelpers are the routes that save nothing (#1137). Their unsaved
// request is sealed and guarded like any other, but needs no verified user or
// case-creation right: those gated case writes, and these never wrote a case.
var statelessHelpers = map[string]bool{
	"POST /v1/products/import": true, "POST /v1/products/extract": true, "POST /v1/products/extract-media": true,
	"POST /v1/products/money-prefill": true, "POST /v1/products/hts-suggest": true, "POST /v1/products/parts-hts-suggest": true,
	"POST /v1/products/cost-estimate": true, "POST /v1/products/family-check": true, "POST /v1/adcvd/check": true,
}

// privacyWorkflow runs after identity and admission middleware, regardless of
// metering. Body projection happens before any workflow or response-cache read.
func (a *api) privacyWorkflow(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.d.Privacy == nil {
			h(w, r)
			return
		}
		if a.d.PrivacyAuthority == nil {
			a.fail(w, r, confidential.ErrDenied)
			return
		}
		// Batch children receive their own source/lease in createCase.
		if r.URL.Path == "/v1/cases/batch" {
			h(w, r)
			return
		}
		if a.publicExampleCase(r) {
			// A pinned example is public data from published rulings, shown to a
			// browser as written: no projection is compiled for it.
			w.Header().Set("X-Unde-Privacy-View", "human")
			a.serveExample(w, r, h)
			return
		}
		var body any = map[string]any{}
		var original []byte
		isJSON := r.Body != nil && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/")
		if isJSON {
			var err error
			original, err = io.ReadAll(io.LimitReader(r.Body, (8<<20)+1))
			if err != nil || len(original) > 8<<20 {
				a.fail(w, r, confidential.ErrInputTooLarge)
				return
			}
			if len(bytes.TrimSpace(original)) > 0 {
				if json.Unmarshal(original, &body) != nil {
					writeError(w, http.StatusBadRequest, "invalid_input", "request body is not valid JSON", nil)
					return
				}
			}
		}
		next, end, clean, err := a.beginPrivacy(r, body)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		defer end()
		if isJSON && len(original) > 0 {
			b, e := json.Marshal(clean)
			if e != nil {
				a.fail(w, r, confidential.ErrAmbiguousEntity)
				return
			}
			next.Body = io.NopCloser(bytes.NewReader(b))
			next.ContentLength = int64(len(b))
		}
		a.privacyHandlerOutput(w, next, h)
	}
}
func (a *api) beginPrivacy(r *http.Request, body any) (*http.Request, func(), any, error) {
	auth := a.d.PrivacyAuthority
	rt := a.d.Privacy
	caseID := ""
	if strings.HasPrefix(r.URL.Path, "/v1/cases/") {
		caseID = r.PathValue("id")
	}
	var raw *store.Case
	p := a.principalOf(r)
	tenant, subject := "", ""
	if caseID != "" {
		c, err := a.loadCase(r)
		if err != nil {
			return r, nil, nil, err
		}
		raw = &c
		tenant = c.Workspace
		if tenant == "" {
			tenant = c.Owner
		}
		if tenant == "" {
			tenant = "legacy-public"
		}
	}
	if tenant == "" {
		owner, ws := p.newCaseScope()
		tenant = ws
		if tenant == "" {
			tenant = owner
		}
	}
	switch {
	case p.Admin:
		subject = "operator"
	case p.Email != "":
		subject = p.UserOwner
	case p.HasKey:
		subject = "key_" + p.KeyID
	case p.Owner != "":
		subject = p.Owner
	default:
		subject = newCaseID()
	}
	if tenant == "" {
		tenant = "legacy-public"
	}
	cp := privacyPrincipal(tenant, subject)
	ctx := auth.WithAccess(r.Context(), cp, a.privacyAccess(r, p))
	resolvedBody, sourceCase, sealedTyped, sourceErr := a.sourceBody(r, body, ctx, cp)
	if sourceErr != nil {
		return r, nil, nil, sourceErr
	}
	ctx = workflow.WithSealedTypedText(ctx, sealedTyped...)
	body = resolvedBody
	if caseID == "" {
		caseID = newCaseID()
	}
	input := map[string]any{"body": body}
	if raw != nil {
		compiled := *raw
		if isListRow(r.Context()) {
			compiled = listRowCase(*raw)
		}
		v, err := workflow.JSONValue(compiled)
		if err != nil {
			return r, nil, nil, err
		}
		input["case"] = v
	}
	source := "view"
	if r.Method != "GET" {
		parts := strings.Split(strings.TrimRight(r.URL.Path, "/"), "/")
		source = parts[len(parts)-1]
	}
	digestInput := map[string]any{"body": body}
	if raw != nil {
		digestInput["case_source"] = store.PrivacySourceDigest(*raw)
	}
	encoded, err := json.Marshal(digestInput)
	if err != nil {
		return r, nil, nil, confidential.ErrAmbiguousEntity
	}
	expected := uint64(0)
	if raw != nil {
		expected = raw.PrivacySourceVersion
	}
	scope, err := auth.BeginSource(ctx, cp, caseID, source, rt.SourceDigest(source, string(encoded)), raw == nil, expected)
	if err != nil {
		return r, nil, nil, err
	}
	if r.Method == http.MethodGet {
		ctx = workflow.WithReadMemo(ctx)
	}
	purpose := confidential.PurposeCustomerWorkflow
	if p.HasKey || confidential.ModelAudience(r.Context()) {
		purpose = confidential.PurposeMCPModel
	}
	var compiled confidential.Compiled
	var projected any
	if sourceCase != nil {
		if err = auth.ClaimImport(ctx, cp, *sourceCase, scope); err != nil {
			return r, nil, nil, err
		}
		compiled, projected, err = workflow.CompileImportedValue(ctx, rt, cp, sourceCase.Scope, scope, a.privacyGroups(), input, purpose)
	} else {
		compiled, projected, err = workflow.CompileValue(ctx, rt, cp, scope, a.privacyGroups(), input, purpose)
	}
	if err != nil {
		return r, nil, nil, err
	}
	ctx, op, err := rt.BindCompiled(ctx, cp, purpose, compiled)
	if err != nil {
		return r, nil, nil, err
	}
	state := &privacyState{caseID: caseID, op: op}
	out := projected.(map[string]any)
	op.SetTextGroups(a.privacyGroups())
	if raw != nil {
		b, e := json.Marshal(out["case"])
		if e != nil {
			op.End()
			return r, nil, nil, e
		}
		var c store.Case
		if e = json.Unmarshal(b, &c); e != nil {
			op.End()
			return r, nil, nil, e
		}
		c.PrivacyBasis = inputFingerprint(*raw)
		state.snapshot = &c
	}
	var publicProduct *domain.Product
	if state.snapshot != nil {
		publicProduct = state.snapshot.Product
	} else if b, ok := out["body"].(map[string]any); ok {
		if pv, ok := b["product"]; ok && pv != nil {
			encoded, e := json.Marshal(pv)
			if e == nil {
				var product domain.Product
				if json.Unmarshal(encoded, &product) == nil {
					publicProduct = &product
				}
			}
		}
	}
	ctx = workflow.WithPublicProduct(ctx, publicProduct)
	ctx = context.WithValue(ctx, privacyStateKey{}, state)
	base := uint64(0)
	if raw != nil {
		base = raw.PrivacySourceVersion
	}
	ctx = store.WithPrivacyWrite(ctx, caseID, base, func(ctx context.Context) error {
		return auth.Authorize(ctx, cp, scope, confidential.PurposeCustomerWorkflow)
	})
	return r.WithContext(ctx), op.End, withoutHandlerTables(source, out["body"]), nil
}

// withoutHandlerTables drops the rows of the projected typed tables from the
// body an extraction handler reads, keeping each table's file, part, source and
// fixed reasons (the draft warns from those), except a small spreadsheet,
// whose sheets keep their rows for the code parser (#1180). The facts were already
// regenerated from the rows, the draft never carries them, and they would
// double the body the handler's size limit counts, halving the size of
// document that can be extracted. A scanned document whose tables all came
// from OCR keeps its rows when they fit: the handler reads them as a parts
// list by code (#1199).
func withoutHandlerTables(source string, body any) any {
	m, ok := body.(map[string]any)
	if !ok || source != "extract" {
		return body
	}
	sf, ok := m["sheet_facts"].(map[string]any)
	if !ok {
		return body
	}
	tables, ok := sf["tables"].([]any)
	if !ok {
		return body
	}
	if allOCR(tables) {
		if b, err := json.Marshal(m); err == nil && len(b) <= maxBody {
			return body
		}
	}
	// Spreadsheet sheets small enough to be a parts list keep their rows: the
	// handler reads it with code (sheetDraft), keeping the file's own groups
	// and plant capabilities (#1180). Without them it fell back to the AI
	// reader every time. bom.Parse refuses more than bom.MaxRows rows anyway.
	keepRows, total := len(tables) > 0, 0
	for _, t := range tables {
		tm, ok := t.(map[string]any)
		rows, hasRows := tm["rows"].([]any)
		if !ok || !hasRows || tm["source"] != extract.TableSheet {
			keepRows = false
			break
		}
		total += len(rows)
	}
	keepRows = keepRows && total <= bom.MaxRows+20
	slim := make([]any, 0, len(tables))
	for _, t := range tables {
		tm, ok := t.(map[string]any)
		if !ok {
			return body
		}
		keep := map[string]any{}
		if keepRows {
			keep["rows"] = tm["rows"]
		}
		for _, k := range []string{"file", "part", "source", "reason"} {
			if v, has := tm[k]; has {
				keep[k] = v
			}
		}
		slim = append(slim, keep)
	}
	cp := make(map[string]any, len(m))
	for k, v := range m {
		cp[k] = v
	}
	scp := make(map[string]any, len(sf))
	for k, v := range sf {
		scp[k] = v
	}
	scp["tables"] = slim
	cp["sheet_facts"] = scp
	return cp
}

func allOCR(tables []any) bool {
	for _, t := range tables {
		if tm, ok := t.(map[string]any); !ok || tm["source"] != extract.TableOCR {
			return false
		}
	}
	return len(tables) > 0
}

// publicExampleCase is a browser (no API key, no model) reading a pinned case.
// A copy is made by sending the shown case as a new request, which the
// privacy workflow projects like any other.
func (a *api) publicExampleCase(r *http.Request) bool {
	id := r.PathValue("id")
	p := a.principalOf(r)
	if r.Method != http.MethodGet || r.Pattern != "GET /v1/cases/{id}" || id == "" || confidential.ModelAudience(r.Context()) || p.HasKey || p.Admin || r.Header.Get("X-API-Key") != "" {
		return false
	}
	headers, ok := a.d.Cases.(store.PrivacyHeaders)
	if !ok {
		return false
	}
	h, err := workflow.MemoHeader(r.Context(), headers, id)
	return err == nil && h.Pinned
}

func (a *api) privacyAccess(r *http.Request, initial principal) func(context.Context, store.PrivacyHeader, confidential.Purpose) error {
	secret := r.Header.Get("X-API-Key")
	return func(ctx context.Context, h store.PrivacyHeader, purpose confidential.Purpose) error {
		p := initial
		if p.HasKey {
			if a.d.APIKeys == nil {
				return confidential.ErrDenied
			}
			k, err := a.d.APIKeys.Authenticate(ctx, secret)
			if err != nil {
				if errors.Is(err, apikey.ErrInvalid) {
					return confidential.ErrDenied
				}
				return err
			}
			if k.ID != p.KeyID {
				return confidential.ErrDenied
			}
			p.KeyWorkspace = k.Workspace
			p.KeyRole = teams.Role(k.Role)
		}
		if p.Email != "" && a.d.Workspaces != nil {
			ws, err := a.d.Workspaces.Of(ctx, p.Email)
			if errors.Is(err, teams.ErrNotFound) {
				p.Workspace = ""
				p.Role = ""
			} else if err != nil {
				return err
			} else {
				p.Workspace = ws.ID
				p.Role, _ = ws.RoleOf(p.Email)
			}
		}
		if !h.Pending {
			headers, ok := a.d.Cases.(store.PrivacyHeaders)
			if !ok {
				return confidential.ErrDenied
			}
			current, err := workflow.MemoHeader(ctx, headers, h.ID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return confidential.ErrDenied
				}
				return err
			}
			if current.SourceVersion != h.SourceVersion {
				return confidential.ErrStale
			}
			h = current
		}
		stateless := h.Pending && statelessHelpers[r.Pattern]
		if a.d.StrictAuth && !p.Verified() && !h.Pinned && !stateless {
			return confidential.ErrDenied
		}
		// A pinned example is public: a signed-out browser reading it sees it as
		// written; an API key or a model never does.
		publicRead := h.Pinned && r.Method == http.MethodGet && !p.HasKey && !confidential.ModelAudience(r.Context())
		if purpose == confidential.PurposeHuman && !p.signedIn() && !publicRead {
			return confidential.ErrDenied
		}
		if h.Pending {
			if h.Workspace != "" {
				ws, _ := p.wsScope()
				if ws != h.Workspace {
					return confidential.ErrDenied
				}
			}
			if !stateless && !p.mayCreateCases() {
				return confidential.ErrDenied
			}
			return nil
		}
		c := store.Case{ID: h.ID, Owner: h.Owner, Workspace: h.Workspace, Pinned: h.Pinned, DataRegion: h.DataRegion}
		if !p.canSee(c, a.d.CaseOwnership) {
			return confidential.ErrDenied
		}
		need := permOf(r)
		if purpose == confidential.PurposeMaintenance || purpose == confidential.PurposeHuman {
			need = permRead
		}
		if !p.allows(c, need) {
			return confidential.ErrDenied
		}
		return nil
	}
}

// detachPrivacy gives background work its own bounded lease instead of sharing
// a lease that the HTTP handler will release as soon as its caller goes away.
func (a *api) detachPrivacy(ctx context.Context) (context.Context, func(), error) {
	if a.d.Privacy == nil {
		return ctx, func() {}, nil
	}
	op, ok := enforce.OperationFrom(ctx)
	if !ok {
		return ctx, nil, confidential.ErrDenied
	}
	bound, child, err := a.d.Privacy.BindContext(ctx, op.Principal(), op.Ref(), op.Purpose())
	if err != nil {
		return ctx, nil, err
	}
	child.InheritTextGroups(op)
	return bound, child.End, nil
}

func (a *api) privacyPrepared(ctx context.Context, v any) (any, error) {
	if a.d.Privacy == nil {
		return v, nil
	}
	j, err := workflow.JSONValue(v)
	if err != nil {
		return nil, err
	}
	return workflow.PrepareValue(ctx, a.d.Privacy, a.privacyGroups(), j)
}

type listRowKey struct{}

func withListRow(ctx context.Context) context.Context {
	return context.WithValue(ctx, listRowKey{}, true)
}

func isListRow(ctx context.Context) bool { v, _ := ctx.Value(listRowKey{}).(bool); return v }

// listRowCase is the part of a case a list row shows. A list row's view
// compiles only this, not the whole case and its plan (#1157).
func listRowCase(c store.Case) store.Case {
	out := store.Case{ID: c.ID, Date: c.Date, Owner: c.Owner, Workspace: c.Workspace, Pinned: c.Pinned, DataRegion: c.DataRegion,
		DisplayName: c.DisplayName, PrivacySourceVersion: c.PrivacySourceVersion, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
	if c.Product != nil {
		out.Product = &domain.Product{Name: c.Product.Name}
	} else {
		out.Facts = titleWords(c.Facts, 8)
	}
	out.Prediction.Origin = c.Prediction.Origin
	out.Triage.Route = c.Triage.Route
	return out
}
