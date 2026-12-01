package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// #1152: the signed-in results cards showed [PERSON_…] and [COMPANY_…]
// tokens in place of the product name.
func TestCaseListShowsTheRealProductName(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		t.Run(map[bool]string{false: "own", true: "pinned"}[pinned], func(t *testing.T) { listTitle(t, pinned) })
	}
}

func listTitle(t *testing.T, pinned bool) {
	hs, _, mem := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
	})
	var body map[string]any
	_ = json.Unmarshal([]byte(heatGunBody(t)), &body)
	body["product"].(map[string]any)["name"] = "Bellweather Ostrander gas heater"
	raw, _ := json.Marshal(body)
	code, out := hs.doAs(t, "POST", "/v1/cases/predict", string(raw), user("zoe"))
	if code != 201 {
		t.Fatalf("predict: %d %v", code, out)
	}
	id, _ := out["id"].(string)
	viewer := user("zoe")
	if pinned {
		c, err := mem.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		c.Pinned = true
		if err := mem.Put(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		viewer = user("amy")
	}
	code, out = hs.doAs(t, "GET", "/v1/cases", "", viewer)
	if code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	for _, r := range out["cases"].([]any) {
		row := r.(map[string]any)
		if row["id"] != id {
			continue
		}
		for _, k := range []string{"display_name", "product_name"} {
			v, _ := row[k].(string)
			if strings.Contains(v, "[") || !strings.Contains(v, "gas heater") {
				t.Errorf("%s = %q", k, v)
			}
		}
		return
	}
	t.Fatalf("case missing from list: %v", out)
}
