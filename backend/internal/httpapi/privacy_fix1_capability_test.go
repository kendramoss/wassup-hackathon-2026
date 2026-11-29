package httpapi

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"strings"
	"testing"
)

func TestModelCannotMintSupplierCapabilityAndHumanFlowStillWorks(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	e := newRoleEnv(t, true, func(d *Deps) { d.APIKeys = keys; enableWorkflowPrivacy(t, d) })
	id := e.wsCase()
	key, _, err := keys.IssueForWorkspace(context.Background(), e.wsID, apikey.RoleEditor, "model", 100)
	if err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"X-API-Key": key}
	path := "/v1/cases/" + id + "/supplier-declarations"
	body := `{"supplier_name":"Quietcopper","parts":[0]}`
	before, err := e.cs.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	code, out := e.hs.doAs(t, "POST", path, body, headers)
	if code != 403 {
		t.Fatalf("model minted supplier credential: %d %v", code, out)
	}
	after, _ := e.cs.Get(context.Background(), id)
	if len(after.SupplierRequests) != len(before.SupplierRequests) {
		t.Fatal("blocked model request created a supplier invitation")
	}
	code, out = e.hs.doAs(t, "POST", path, body, user("dave"))
	if code != 201 {
		t.Fatalf("human supplier link %d %v", code, out)
	}
	invitation, _ := out["declaration_path"].(string)
	if !strings.Contains(invitation, "#") {
		t.Fatalf("human credential missing: %v", out)
	}
	token := strings.SplitN(invitation, "#", 2)[1]
	code, _ = e.hs.doAs(t, "GET", "/v1/supplier-declaration", "", declTok(token))
	if code != 200 {
		t.Fatal("human-issued credential not usable", code)
	}
	cs := mcpClient(t, e.hs, headers)
	result, structured := callTool(t, cs, "get_case", map[string]any{"case_id": id})
	if result.IsError {
		t.Fatalf("model case read failed %s", text(result))
	}
	channels := text(result) + stringMustJSON(structured)
	if strings.Contains(channels, token) || strings.Contains(channels, "declaration_path") {
		t.Fatal("supplier credential re-exposed by model case view")
	}
	code, status := e.hs.doAs(t, "GET", path, "", headers)
	if code != 200 || strings.Contains(stringMustJSON(status), token) || strings.Contains(stringMustJSON(status), "declaration_path") {
		t.Fatal("supplier list exposed human capability", code, status)
	}
}
func TestAllHumanCapabilityRepresentationsAreRemoved(t *testing.T) {
	v := map[string]any{"declaration_path": "/supplier-declaration#credential", "review_path": "/review#credential", "nested": []any{map[string]any{"token": "credential", "declaration_url": "https://example.test/supplier-declaration#credential"}}}
	if strings.Contains(stringMustJSON(withoutCapabilities(v)), "credential") {
		t.Fatal("human capability alias survived")
	}
}
