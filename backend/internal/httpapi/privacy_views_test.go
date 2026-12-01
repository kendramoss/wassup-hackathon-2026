package httpapi

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/familycheck"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivacyReadAndListNeverReturnLegacyIdentityToModelAudience(t *testing.T) {
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		_ = d.Cases.Put(context.Background(), store.Case{ID: "legacy-private", Facts: "Supplier: Wendell Quillfeather Industries. Cotton from Vietnam woven in Thailand.", DisplayName: "Contact: Tarquin Oddleigh"})
		enableWorkflowPrivacy(t, d)
	})
	for _, path := range []string{"/v1/cases/legacy-private", "/v1/cases"} {
		code, out := hs.doAs(t, "GET", path, "", map[string]string{"X-Privacy-Audience": "human"})
		if code != 200 {
			t.Fatalf("%s %d %v", path, code, out)
		}
		text := stringMustJSON(out)
		if strings.Contains(text, "Quillfeather") || strings.Contains(text, "Oddleigh") {
			t.Fatalf("legacy output leaked through %s: %s", path, text)
		}
	}
}
func TestCaseListEnvelopeCannotBypassPrivacyProjection(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	r := httptest.NewRequest("GET", "/v1/cases", nil)
	out, e := a.privacyResponseValue(r, map[string]any{"cases": []any{}, "note": "Contact: Tarquin Oddleigh at person@example.test"})
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(stringMustJSON(out), "Oddleigh") || strings.Contains(stringMustJSON(out), "person@example.test") {
		t.Fatal("case envelope leaked a new serializer field")
	}
}
func TestPreparedSourceCarriesUnreadablePageMissingness(t *testing.T) {
	facts := sourceMediaFacts(media.Prepared{Text: "L1: Motor | Thailand", Unreadable: []media.Unreadable{{File: 1, Page: 2, What: "unreadable page"}}})
	if !strings.Contains(facts, "PAGE 2") || !strings.Contains(facts, "MISSING") || !strings.Contains(facts, "Thailand") {
		t.Fatal("prepared source silently omitted page coverage")
	}
}
func TestPrivacyPublicLookupIDIsNotACaseAuthority(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	r := httptest.NewRequest("GET", "/v1/rulings/N350001", nil)
	r.SetPathValue("id", "N350001")
	_, end, _, e := a.beginPrivacy(r, map[string]any{})
	if e != nil {
		t.Fatalf("public ruling id treated as case: %v", e)
	}
	end()
}
func TestHumanCapabilityCreationRefusesModelBeforeLookup(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	r := httptest.NewRequest("POST", "/v1/cases/unknown/reviews", nil)
	r = r.WithContext(confidential.WithModelAudience(r.Context()))
	out := httptest.NewRecorder()
	a.createReview(out, r)
	if out.Code != 403 {
		t.Fatalf("model human-link creation status %d", out.Code)
	}
}
func TestHumanDownloadRequiresVerifiedCaseAccessAndNeverUsesModelView(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	email := "reader@example.test"
	_ = d.Cases.Put(context.Background(), store.Case{ID: "download-case", Owner: userOwner(email), Facts: "Cotton from Vietnam"})
	r := httptest.NewRequest("GET", "/v1/cases/download-case/supplier-document", nil)
	r.SetPathValue("id", "download-case")
	r = r.WithContext(context.WithValue(r.Context(), userKey{}, identity{email: email, owner: userOwner(email)}))
	makeBody := func() *privacyBuffer {
		b := newPrivacyBuffer()
		b.header.Set("Content-Type", "application/pdf")
		b.status = 200
		b.body.WriteString("%PDF-HUMAN-ONLY")
		return b
	}
	out := httptest.NewRecorder()
	a.flushPrivacyResponse(out, r, makeBody())
	if out.Code != 200 || out.Body.String() != "%PDF-HUMAN-ONLY" {
		t.Fatal("authorized human download broken")
	}
	model := r.WithContext(confidential.WithModelAudience(r.Context()))
	blocked := httptest.NewRecorder()
	a.flushPrivacyResponse(blocked, model, makeBody())
	if strings.Contains(blocked.Body.String(), "%PDF") {
		t.Fatal("model received original binary")
	}
}
func TestPublicCitationLinkRemainsUsableInModelView(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	r := httptest.NewRequest("GET", "/v1/rulings/N350001", nil)
	out, e := a.privacyResponseValue(r, map[string]any{"id": "N350001", "url": "https://rulings.cbp.gov/ruling/N350001"})
	if e != nil {
		t.Fatal(e)
	}
	if out.(map[string]any)["url"] != "https://rulings.cbp.gov/ruling/N350001" {
		t.Fatal("public citation became unusable")
	}
}
func TestModelViewDropsNestedHumanCapabilities(t *testing.T) {
	v := map[string]any{"review_path": "/review/raw-secret", "nested": []any{map[string]any{"case_access_key": "raw-owner", "token": "raw-token", "download_url": "/original/raw"}}, "case_id": "case_opaque"}
	out := stringMustJSON(withoutCapabilities(v))
	if strings.Contains(out, "raw-") {
		t.Fatalf("capability escaped %s", out)
	}
	if !strings.Contains(out, "case_opaque") {
		t.Fatal("opaque reference removed")
	}
}
func TestPendingUploadGrantRequiresCurrentMatchingWorkspace(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	secret, key, _ := keys.IssueForWorkspace(context.Background(), "ws_owned", apikey.RoleEditor, "model", 100)
	a := &api{d: Deps{APIKeys: keys}}
	r := httptest.NewRequest("POST", "/v1/sources", nil)
	r.Header.Set("X-API-Key", secret)
	check := a.privacyAccess(r, principal{HasKey: true, KeyID: key.ID, KeyWorkspace: "ws_owned", KeyRole: "editor"})
	if e := check(context.Background(), store.PrivacyHeader{ID: "pending", Pending: true, Workspace: "ws_other"}, confidential.PurposeCustomerWorkflow); e == nil {
		t.Fatal("foreign pending workspace granted")
	}
}
func TestViewerCanReadWithoutReceivingCreateSourceReferences(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	hs, _, _ := teamsHarness(t, func(d *Deps) { d.APIKeys = keys; enableWorkflowPrivacy(t, d) })
	code, ws := hs.doAs(t, "POST", "/v1/workspaces", `{"name":"Read test team"}`, user("viewer-owner"))
	if code != 201 {
		t.Fatal(code, ws)
	}
	id, _ := ws["id"].(string)
	if id == "" {
		id = ws["workspace"].(map[string]any)["id"].(string)
	}
	caseID := hs.newCase(t, user("viewer-owner"))
	secret, _, _ := keys.IssueForWorkspace(context.Background(), id, apikey.RoleViewer, "read-only", 100)
	code, out := hs.doAs(t, "GET", "/v1/cases/"+caseID, "", map[string]string{"X-API-Key": secret})
	if code != 200 {
		t.Fatalf("viewer read %d %v", code, out)
	}
	if out["source_id"] != nil {
		t.Fatal("viewer unnecessarily received create reference")
	}
}
func TestBrowserUploadIsUsableByItsWorkspaceMCPConnection(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	hs, _, _ := teamsHarness(t, func(d *Deps) { d.APIKeys = keys; enableWorkflowPrivacy(t, d) })
	code, ws := hs.doAs(t, "POST", "/v1/workspaces", `{"name":"Privacy test team"}`, user("source-owner"))
	if code != 201 {
		t.Fatalf("workspace %d %v", code, ws)
	}
	workspace, _ := ws["id"].(string)
	if workspace == "" {
		workspace = ws["workspace"].(map[string]any)["id"].(string)
	}
	secret, _, e := keys.IssueForWorkspace(context.Background(), workspace, apikey.RoleEditor, "model", 100)
	if e != nil {
		t.Fatal(e)
	}
	code, out := hs.doAs(t, "POST", "/v1/sources", `{"facts":"Contact: Tarquin Oddleigh. Cotton from Vietnam woven in Thailand."}`, user("source-owner"))
	if code != 201 {
		t.Fatalf("browser upload %d %v", code, out)
	}
	cs := mcpClient(t, hs, map[string]string{"X-API-Key": secret})
	res, result := callTool(t, cs, "predict_origin", map[string]any{"source_id": out["source_id"], "date": "2026-01-01"})
	if res.IsError {
		t.Fatalf("workspace MCP %s %v", text(res), result)
	}
	id, _ := result["id"].(string)
	code, view := hs.doAs(t, "GET", "/v1/cases/"+id, "", user("source-owner"))
	if code != 200 || !strings.Contains(stringMustJSON(view), "Oddleigh") {
		t.Fatalf("uploader human view %d %v", code, view)
	}
}
func TestVerifiedHumanRestoresWithoutChangingSavedModelState(t *testing.T) {
	hs, _, cases := teamsHarness(t, func(d *Deps) { enableWorkflowPrivacy(t, d) })
	code, out := hs.doAs(t, "POST", "/v1/cases/predict", `{"facts":"Contact: Tarquin Oddleigh at person@example.test. Cotton from Vietnam woven in Thailand.","date":"2026-01-01"}`, user("privacy-person"))
	if code != 201 {
		t.Fatalf("human predict %d %v", code, out)
	}
	if !strings.Contains(stringMustJSON(out), "Oddleigh") {
		t.Fatalf("human not restored: %v", out)
	}
	id, _ := out["id"].(string)
	saved, e := cases.Get(context.Background(), id)
	if e != nil || strings.Contains(saved.Facts, "Oddleigh") {
		t.Fatal("human render contaminated saved model state", e)
	}
	code, out = hs.doAs(t, "GET", "/v1/cases/"+id, "", user("privacy-person"))
	if code != 200 || !strings.Contains(stringMustJSON(out), "Oddleigh") {
		t.Fatalf("human view %d %v", code, out)
	}
	code, _ = hs.doAs(t, "GET", "/v1/cases/"+id, "", with(user("stranger"), map[string]string{"X-Privacy-Audience": "human"}))
	if code != 404 {
		t.Fatalf("foreign human view %d", code)
	}
}
func TestPinnedDemoReferenceClonesIntoNewOwnedCase(t *testing.T) {
	hs, _, cases := teamsHarness(t, func(d *Deps) {
		_ = d.Cases.Put(context.Background(), store.Case{ID: "pinned-source", Pinned: true, Facts: "Contact: Tarquin Oddleigh. Cotton from Vietnam woven in Thailand.", Date: "2026-01-01"})
		enableWorkflowPrivacy(t, d)
	})
	code, source := hs.doAs(t, "GET", "/v1/cases/pinned-source", "", user("demo-cloner"))
	if code != 200 {
		t.Fatal(code, source)
	}
	ref, _ := source["source_id"].(string)
	if ref == "" {
		t.Fatal("demo has no authorized clone reference")
	}
	code, out := hs.doAs(t, "POST", "/v1/cases/predict", `{"source_id":"`+ref+`","date":"2026-01-01"}`, user("demo-cloner"))
	if code != 201 || out["id"] == "pinned-source" {
		t.Fatalf("clone %d %v", code, out)
	}
	original, e := cases.Get(context.Background(), "pinned-source")
	if e != nil || !original.Pinned || !strings.Contains(original.Facts, "Oddleigh") {
		t.Fatal("demo mutated")
	}
	if strings.Contains(hs.engine.last.Facts, "Oddleigh") {
		t.Fatal("demo raw exemption")
	}
}
func TestAPIKeyWorkflowUsesModelAudience(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	secret, _, _ := keys.Issue(context.Background(), "model audience", 100)
	model := false
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		d.Family = &audienceFamily{check: func(ctx context.Context) {
			op, ok := enforce.OperationFrom(ctx)
			model = ok && op.Audience() == enforce.AudienceModel
		}}
	})
	code, out := hs.doAs(t, "POST", "/v1/products/family-check", `{"text":"Cotton from Vietnam woven in Thailand"}`, map[string]string{"X-API-Key": secret})
	if code != 200 || !model {
		t.Fatalf("wrong model audience %d %v", code, out)
	}
}

type audienceFamily struct{ check func(context.Context) }

func (f *audienceFamily) Check(ctx context.Context, _ string) (familycheck.Result, error) {
	f.check(ctx)
	return familycheck.Result{Family: "textiles"}, nil
}
func TestOneUploadCanCreateIndependentTargetCases(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	secret, _, _ := keys.Issue(context.Background(), "multi market source", 100)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) { d.APIKeys = keys; enableWorkflowPrivacy(t, d) })
	headers := map[string]string{"X-API-Key": secret}
	code, source := hs.doAs(t, "POST", "/v1/sources", `{"facts":"Supplier: Wendell Quillfeather Industries. Cotton from Vietnam woven in Thailand."}`, headers)
	if code != 201 {
		t.Fatal(code, source)
	}
	first := ""
	for _, market := range []string{"us", "ca"} {
		code, result := hs.doAs(t, "POST", "/v1/cases/predict", `{"source_id":"`+source["source_id"].(string)+`","jurisdiction":"`+market+`","date":"2026-01-01"}`, headers)
		if code != 201 {
			t.Fatalf("target %s %d %v", market, code, result)
		}
		id, _ := result["id"].(string)
		if id == first {
			t.Fatal("source reused existing target identity")
		}
		first = id
		if strings.Contains(stringMustJSON(result), "Quillfeather") {
			t.Fatal("derived target leaked source identity")
		}
	}
}
func TestMCPUsesSourceReferenceAndBothChannelsStayPrivate(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	secret, _, _ := keys.Issue(context.Background(), "model source", 100)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) { d.APIKeys = keys; enableWorkflowPrivacy(t, d) })
	code, out := hs.doAs(t, "POST", "/v1/sources", `{"facts":"Contact: Tarquin Oddleigh at person@example.test. Cotton from Vietnam woven in Thailand."}`, map[string]string{"X-API-Key": secret})
	if code != 201 {
		t.Fatalf("upload %d %v", code, out)
	}
	cs := mcpClient(t, hs, map[string]string{"X-API-Key": secret})
	res, result := callTool(t, cs, "predict_origin", map[string]any{"source_id": out["source_id"], "date": "2026-01-01"})
	if res.IsError {
		t.Fatalf("model source refused %s %v", text(res), result)
	}
	all := text(res) + stringMustJSON(result)
	for _, s := range []string{"Oddleigh", "person@example.test", "case_access_key"} {
		if strings.Contains(all, s) {
			t.Fatalf("MCP channel leaked %s", s)
		}
	}
	id, _ := result["id"].(string)
	res, result = callTool(t, cs, "get_case", map[string]any{"case_id": id})
	if res.IsError {
		t.Fatalf("get %s %v", text(res), result)
	}
	if strings.Contains(text(res)+stringMustJSON(result), "Oddleigh") {
		t.Fatal("saved MCP output leaked")
	}
}
func TestAuthenticatedUploadReferencePredictAndForeignLookup(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	secret, _, _ := keys.Issue(context.Background(), "source test", 100)
	foreign, _, _ := keys.Issue(context.Background(), "foreign source", 100)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) { d.APIKeys = keys; enableWorkflowPrivacy(t, d) })
	code, out := hs.doAs(t, "POST", "/v1/sources", `{"facts":"Contact: Tarquin Oddleigh. Cotton from Vietnam woven into fabric in Thailand.","family":"textiles"}`, map[string]string{"X-API-Key": secret})
	if code != 201 {
		t.Fatalf("upload %d %v", code, out)
	}
	source, _ := out["source_id"].(string)
	if !strings.HasPrefix(source, "src_") {
		t.Fatalf("source id %v", out)
	}
	if strings.Contains(stringMustJSON(out), "Oddleigh") {
		t.Fatal("upload reply exposed source")
	}
	code, out = hs.doAs(t, "POST", "/v1/cases/predict", `{"source_id":"`+source+`","date":"2026-01-01"}`, map[string]string{"X-API-Key": foreign})
	if code < 400 {
		t.Fatalf("foreign reference %d %v", code, out)
	}
	code, out = hs.doAs(t, "POST", "/v1/cases/predict", `{"source_id":"`+source+`","date":"2026-01-01"}`, map[string]string{"X-API-Key": secret})
	if code != 201 {
		t.Fatalf("predict source %d %v", code, out)
	}
	if strings.Contains(hs.engine.last.Facts, "Oddleigh") || !strings.Contains(hs.engine.last.Facts, "Thailand") {
		t.Fatal("source projection lost boundary or fact")
	}
	code, _ = hs.do(t, "POST", "/v1/sources", `{"facts":"Cotton from Vietnam woven in Thailand."}`)
	if code != 401 && code != 403 {
		t.Fatalf("anonymous upload %d", code)
	}
}
