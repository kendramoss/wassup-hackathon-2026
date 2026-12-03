package httpapi

import (
	"strings"
	"sync"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/caseagent"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// AMENDMENT 3 at the HTTP and MCP boundary: pasted table text that names a
// supplier or contact, in any of the five text formats under any of the three
// party headers, has those columns left out on every route that takes client
// text, or is refused whole with the fixed message and not one provider call.
// No party name ever reaches the provider. Prose that merely names a supplier
// keeps the existing behaviour.

var tabularFormats = map[string]func(h string) string{
	"pipe without prefix": func(h string) string {
		return "Part | " + h + " | Qty\nHousing | Bellweather Ostrander | 4\nGasket | Tarquin Oddleigh | 5\n"
	},
	"csv": func(h string) string {
		return "Part," + h + ",Qty\nHousing,Bellweather Ostrander,4\nGasket,Tarquin Oddleigh,5\n"
	},
	"markdown": func(h string) string {
		return "| Part | " + h + " | Qty |\n| --- | --- | --- |\n| Housing | Bellweather Ostrander | 4 |\n| Gasket | Tarquin Oddleigh | 5 |\n"
	},
	"tsv": func(h string) string {
		return "Part\t" + h + "\tQty\nHousing\tBellweather Ostrander\t4\nGasket\tTarquin Oddleigh\t5\n"
	},
	"semicolon": func(h string) string {
		return "Part;" + h + ";Qty\nHousing;Bellweather Ostrander;4\nGasket;Tarquin Oddleigh;5\n"
	},
}

var tabularHeaders = []string{"Approved Supplier", "Supplier", "Vendor Details"}

var tabularFragments = []string{"Bellweather", "Ostrander", "Tarquin", "Oddleigh"}

func requireNoProviderCall(t *testing.T, label string, run typedRun, out any) {
	t.Helper()
	if n := providerCalls(run); n != 0 {
		t.Errorf("%s: %d provider calls followed the refusal", label, n)
	}
	assertNoFragments(t, label, run.allRequests()+stringMustJSON(out), tabularFragments)
}

func TestTabularPartyTextIsRefusedOnEveryClientTextRoute(t *testing.T) {
	routes := append(matrixRoutes(), matrixRoute{"case facts", func(t *testing.T, text string) (typedRun, int, map[string]any) {
		run := typedHarness(t, nil)
		code, out := run.hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(map[string]any{"facts": text, "date": "2026-01-01"}), map[string]string{"X-API-Key": run.key})
		return run, code, out
	}})
	for fname, build := range tabularFormats {
		for _, h := range tabularHeaders {
			text := build(h)
			for _, rt := range routes {
				run, code, out := rt.run(t, text)
				label := rt.name + " / " + fname + " / " + h
				requireLeftOutOrRefused(t, label, run, code, out)
			}
		}
	}
}

func TestTabularPartyTextIsRefusedOnTheMCPTools(t *testing.T) {
	for fname, build := range tabularFormats {
		for _, h := range tabularHeaders {
			body := build(h)
			for _, tool := range []string{"extract_product", "predict_origin"} {
				run := typedHarness(t, nil)
				cs := mcpClient(t, run.hs, map[string]string{"X-API-Key": run.key})
				args := map[string]any{"facts": body}
				if tool == "predict_origin" {
					args["date"] = "2026-01-01"
				}
				res, out := callTool(t, cs, tool, args)
				label := "mcp " + tool + " / " + fname + " / " + h
				if res.IsError {
					if !strings.Contains(stringMustJSON(out)+text(res), tabularRefusalMessage) {
						t.Errorf("%s: want a refusal carrying the fixed message: %v %q", label, out, text(res))
					}
					requireNoProviderCall(t, label, run, out)
				}
				assertNoFragments(t, label, run.allRequests()+stringMustJSON(out)+text(res), tabularFragments)
			}
		}
	}
}

func TestTabularPartyTextInChatIsRefusedAndProseIsNot(t *testing.T) {
	var raw *llm.Fake
	var mu sync.Mutex
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		raw = &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			return llm.Response{Text: "Confirm the origin with a broker."}, nil
		}}
		d.Agent = caseagent.New(d.Privacy.GuardModel(raw, "agent-capture"), "fake", privacyLocalSearch{}, NewCasePredictor(*d))
	})
	code, out := hs.do(t, "POST", "/v1/cases/predict", `{"facts":"A cordless drill with a motor made in China and a housing made in Vietnam.","date":"2026-01-01"}`)
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	id := out["id"].(string)
	before := len(raw.Calls())
	for fname, build := range tabularFormats {
		for _, h := range tabularHeaders {
			code, out := hs.do(t, "POST", "/v1/cases/"+id+"/ask", stringMustJSON(map[string]any{"question": build(h)}))
			label := "chat / " + fname + " / " + h
			if code != 200 && (code != 422 || !strings.Contains(stringMustJSON(out), tabularRefusalMessage)) {
				t.Errorf("%s: want an answer without the supplier column or the untyped-table refusal, got %d %v", label, code, out)
			}
		}
	}
	_ = before
	for _, c := range raw.Calls() {
		for _, f := range tabularFragments {
			if strings.Contains(stringMustJSON(c), f) {
				t.Errorf("%q reached the provider", f)
			}
		}
	}
	code, out = hs.do(t, "POST", "/v1/cases/"+id+"/ask", `{"question":"Does the supplier Bellweather Ostrander change the origin?"}`)
	if code != 200 {
		t.Fatalf("a question in prose must still be answered: %d %v", code, out)
	}
}
