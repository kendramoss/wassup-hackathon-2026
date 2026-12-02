package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/adcvd"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func adcvdTable() *adcvd.Table {
	return adcvd.NewTable("test-v1", "2026-11-27", []adcvd.Order{
		{Case: "A-570-900", Type: "AD", Country: "The People's Republic of China", Product: "Diamond Sawblades and Parts Thereof", OrderDate: "2009-11-04", Status: "active",
			HTS:         []string{"8202.39.00.00"},
			ScopeNotice: &adcvd.Source{DocumentNumber: "2026-23253", Date: "2026-11-16", URL: "https://www.federalregister.gov/d/2026-23253"}},
		{Case: "A-583-814", Type: "AD", Country: "Taiwan", Product: "Circular Welded Non-Alloy Steel Pipe", Status: "active", HTS: []string{"7306.30"}},
	})
}

type adcvdVerdict struct {
	v     adcvd.Verdict
	asked *int
}

func (r adcvdVerdict) Read(adcvd.Part, adcvd.Order) (adcvd.Verdict, error) {
	*r.asked++
	return r.v, nil
}

func adcvdReaderHarness(t *testing.T, v adcvd.Verdict, asked *int) harness {
	return newHarnessWith(t, "substantial_transformation", func(d *Deps) {
		d.ADCVD = adcvd.NewTable("test-v1", "2026-11-27", []adcvd.Order{
			{Case: "A-570-900", Type: "AD", Country: "China", Product: "Diamond Sawblades and Parts Thereof", Status: "active",
				HTS: []string{"8202.39.00.00"}, ScopeText: "The merchandise covered by the order is diamond sawblades and parts thereof, whether segmented or continuous rim, finished or unfinished, mounted or unmounted, with a core of steel and cutting segments containing diamond grit bonded by metal, for cutting stone, concrete and masonry."},
		})
		d.ADCVDReader = adcvdVerdict{v, asked}
	})
}

// With the scope reader on, the check route asks it and drops an order only
// on "out"; the case view keeps the plain match and asks nothing (D942).
func TestADCVDScopeReaderOnTheRoute(t *testing.T) {
	body := `{"parts":[{"name":"diamond blade segment","hts":"8202.39.00.00","origin":"China"}]}`
	for v, want := range map[adcvd.Verdict]string{adcvd.VerdictOut: "no_match", adcvd.VerdictUnclear: "possible_exposure", adcvd.VerdictIn: "possible_exposure"} {
		asked := 0
		hs := adcvdReaderHarness(t, v, &asked)
		code, out := hs.do(t, "POST", "/v1/adcvd/check", body)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", v, code, out)
		}
		if got := out["parts"].([]any)[0].(map[string]any)["status"]; got != want || asked != 1 {
			t.Errorf("verdict %s: status %v after %d questions, want %s after 1", v, got, asked, want)
		}
		lim := out["limits"].([]any)
		if !strings.Contains(lim[len(lim)-1].(string), "model read each listed order") {
			t.Errorf("limits do not say a model read the scopes: %v", lim)
		}
	}
}

func TestADCVDCaseViewDoesNotAskTheReader(t *testing.T) {
	asked := 0
	hs := adcvdReaderHarness(t, adcvd.VerdictOut, &asked)
	code, out := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, out)
	}
	ac, ok := out["adcvd_check"].(map[string]any)
	if !ok || ac["parts"].([]any)[0].(map[string]any)["status"] != "possible_exposure" || asked != 0 {
		t.Errorf("case view: %v after %d reader questions, want the plain match and none", out["adcvd_check"], asked)
	}
}

func adcvdHarness(t *testing.T) harness {
	return newHarnessWith(t, "substantial_transformation", func(d *Deps) { d.ADCVD = adcvdTable() })
}

func TestADCVDCheckEndpoint(t *testing.T) {
	hs := adcvdHarness(t)
	code, out := hs.do(t, "POST", "/v1/adcvd/check", `{"parts":[
	  {"name":"blade","hts":"8202.39.00.00","origin":"China"},
	  {"name":"blade from Germany","hts":"8202.39.00.00","origin":"Germany"},
	  {"name":"no code","origin":"China"}]}`)
	if code != http.StatusOK || out["snapshot"] != "2026-11-27" {
		t.Fatalf("check = %d %v", code, out)
	}
	parts := out["parts"].([]any)
	var status []string
	for _, p := range parts {
		status = append(status, p.(map[string]any)["status"].(string))
	}
	if !reflect.DeepEqual(status, []string{"possible_exposure", "no_match", "not_checked"}) {
		t.Fatalf("statuses = %v", status)
	}
	m := parts[0].(map[string]any)["matches"].([]any)[0].(map[string]any)
	if m["cases"].([]any)[0] != "A-570-900" || m["order_date"] != "2009-11-04" {
		t.Errorf("match = %v", m)
	}
	n := out["notice"].(string)
	if !strings.Contains(n, "written scope") || !strings.Contains(n, "convenience") || !strings.Contains(n, "does not change the origin answer") {
		t.Errorf("notice = %q", n)
	}
}

func TestADCVDCheckRejectsBadInput(t *testing.T) {
	hs := adcvdHarness(t)
	for _, body := range []string{`{}`, `{"parts":[]}`, `{"parts":[{"hts":"8202.39","origin":"China","bogus":1}]}`, `not json`} {
		if code, out := hs.do(t, "POST", "/v1/adcvd/check", body); code != http.StatusBadRequest || out["code"] != "invalid_input" {
			t.Errorf("%s: %d %v", body, code, out)
		}
	}
	big := `{"parts":[` + strings.TrimSuffix(strings.Repeat(`{"hts":"8202","origin":"China"},`, 201), ",") + `]}`
	if code, _ := hs.do(t, "POST", "/v1/adcvd/check", big); code != http.StatusBadRequest {
		t.Errorf("201 parts: %d", code)
	}
}

// Off by default: no route, no MCP tool, and no field on a case.
func TestADCVDOffByDefault(t *testing.T) {
	hs := newHarness(t, "substantial_transformation")
	if code, _ := hs.do(t, "POST", "/v1/adcvd/check", `{"parts":[{"hts":"8202","origin":"China"}]}`); code != http.StatusNotFound {
		t.Fatalf("route served while off: %d", code)
	}
	tl, err := mcpClient(t, hs, nil).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tl.Tools {
		if tool.Name == "check_adcvd_exposure" {
			t.Fatal("tool listed while off")
		}
	}
	code, out := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, out)
	}
	if _, has := out["adcvd_check"]; has {
		t.Errorf("adcvd_check on a case while off: %v", out["adcvd_check"])
	}
}

func adcvdCaseBody() string {
	p := map[string]any{
		"name": "Stone saw", "hts": "8465.91.00",
		"plants": []map[string]any{{"id": "mx1", "country": "Mexico"}},
		"components": []map[string]any{
			{"name": "diamond blade", "made_in": "China", "hts": "8202.39.00.00"},
			{"name": "steel pipe frame", "made_in": "Taiwan", "hts": "7306.30.5025"},
			{"name": "handle", "made_in": "Vietnam"},
		},
		"operations": []map[string]any{{"name": "assemble the saw", "plant": "mx1", "group": "final_assembly"}},
	}
	b, _ := json.Marshal(map[string]any{"date": "2026-03-01", "family": "pcba_electronic_devices", "product": p})
	return string(b)
}

// The check rides along with a case that gives part codes, and changes
// neither the prediction nor the triage (D939).
func TestADCVDOnACaseIsDisplayOnly(t *testing.T) {
	off := newHarnessWith(t, "substantial_transformation", nil)
	on := adcvdHarness(t)
	_, base := off.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	code, got := on.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, got)
	}
	for _, k := range []string{"prediction", "triage", "router", "economics"} {
		if !reflect.DeepEqual(base[k], got[k]) {
			t.Errorf("%s changed by the AD/CVD check:\n off %v\n on  %v", k, base[k], got[k])
		}
	}
	ac, ok := got["adcvd_check"].(map[string]any)
	if !ok {
		t.Fatalf("adcvd_check missing: %v", got["adcvd_check"])
	}
	parts := ac["parts"].([]any)
	if len(parts) != 3 {
		t.Fatalf("parts = %v", parts)
	}
	status := func(i int) string { return parts[i].(map[string]any)["status"].(string) }
	if status(0) != "possible_exposure" || status(1) != "possible_exposure" || status(2) != "not_checked" {
		t.Errorf("statuses = %s %s %s", status(0), status(1), status(2))
	}
	if parts[0].(map[string]any)["name"] != "diamond blade" {
		t.Errorf("part name = %v", parts[0])
	}
	if !strings.Contains(ac["notice"].(string), "written scope") {
		t.Errorf("notice = %v", ac["notice"])
	}
	// Read back, the same case carries the same check.
	code, again := on.do(t, "GET", "/v1/cases/"+got["id"].(string), "")
	if code != http.StatusOK || again["adcvd_check"] == nil {
		t.Fatalf("GET = %d, adcvd_check %v", code, again["adcvd_check"])
	}
}

// A case without a single part code has nothing to screen: no field.
func TestADCVDNothingToScreen(t *testing.T) {
	on := adcvdHarness(t)
	p := map[string]any{
		"name": "Widget", "plants": []map[string]any{{"id": "mx1", "country": "Mexico"}},
		"components": []map[string]any{{"name": "case", "made_in": "China"}},
		"operations": []map[string]any{{"name": "assemble", "plant": "mx1", "group": "final_assembly"}},
	}
	b, _ := json.Marshal(map[string]any{"date": "2026-03-01", "family": "pcba_electronic_devices", "product": p})
	code, out := on.do(t, "POST", "/v1/cases/predict", string(b))
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, out)
	}
	if _, has := out["adcvd_check"]; has {
		t.Errorf("adcvd_check with no part codes: %v", out["adcvd_check"])
	}
}

func TestADCVDOverMCP(t *testing.T) {
	cs := mcpClient(t, adcvdHarness(t), nil)
	res, out := callTool(t, cs, "check_adcvd_exposure", map[string]any{
		"parts": []any{map[string]any{"name": "blade", "hts": "8202.39.00.00", "origin": "China"}},
	})
	txt := text(res)
	if res.IsError || !strings.Contains(txt, "Possible exposure") || !strings.Contains(txt, "A-570-900") || !strings.Contains(txt, "written scope") {
		t.Fatalf("%s %v", txt, out)
	}
}

const sawScope = "The merchandise covered by the order is diamond sawblades and parts thereof, whether segmented or continuous rim, finished or unfinished, mounted or unmounted, with a core of steel and cutting segments containing diamond grit bonded by metal, for cutting stone, concrete and masonry."

func scopeFirstHarness(t *testing.T, reading string, calls *int) harness {
	m := &llm.Fake{Respond: func(req llm.Request) (llm.Response, error) {
		*calls++
		if strings.Contains(req.System, "screen which") {
			return llm.Response{Text: `{"possible":[1]}`}, nil
		}
		return llm.Response{Text: reading}, nil
	}}
	sf, err := adcvd.NewScopeFirst(m, "gemini-4-argon")
	if err != nil {
		t.Fatal(err)
	}
	return newHarnessWith(t, "substantial_transformation", func(d *Deps) {
		d.ADCVD = adcvd.NewTable("test-v1", "2026-11-27", []adcvd.Order{
			{Case: "A-570-900", Type: "AD", Country: "China", Product: "Diamond Sawblades and Parts Thereof", Status: "active", HTS: []string{"8202.39.00.00"}, ScopeText: sawScope},
		})
		d.ADCVDScopeFirst = sf
	})
}

// With the scope-first check on, the route reads each candidate order's whole
// scope against the part's name; the HTS code is only a hint (D959).
func TestADCVDScopeFirstOnTheRoute(t *testing.T) {
	calls := 0
	hs := scopeFirstHarness(t, `{"verdict":"in","lean":"in","quote":"diamond sawblades and parts thereof","reason":"x"}`, &calls)
	code, out := hs.do(t, "POST", "/v1/adcvd/check", `{"parts":[
	  {"name":"diamond sawblade segment for cutting concrete","origin":"China"},
	  {"name":"diamond sawblade","hts":"8202.39.00.00","origin":"Germany"},
	  {"origin":"China"}]}`)
	if code != http.StatusOK {
		t.Fatalf("check = %d %v", code, out)
	}
	parts := out["parts"].([]any)
	var status []string
	for _, p := range parts {
		status = append(status, p.(map[string]any)["status"].(string))
	}
	if !reflect.DeepEqual(status, []string{"possible_exposure", "no_match", "not_checked"}) {
		t.Fatalf("statuses = %v", status)
	}
	m := parts[0].(map[string]any)["matches"].([]any)[0].(map[string]any)
	if m["reading"] != "in" || m["scope_clause"] != "diamond sawblades and parts thereof" || m["cases"].([]any)[0] != "A-570-900" {
		t.Errorf("match = %v", m)
	}
	if calls != 2 {
		t.Errorf("%d model calls, want a screen and a read for the one part that has an origin with orders", calls)
	}
	if !strings.Contains(out["notice"].(string), "the written scope governs") {
		t.Errorf("notice = %v", out["notice"])
	}
}

func TestADCVDScopeFirstUnclearIsAPersonsToCheck(t *testing.T) {
	calls := 0
	hs := scopeFirstHarness(t, `{"verdict":"unclear","lean":"out","quote":"","reason":"size not stated"}`, &calls)
	_, out := hs.do(t, "POST", "/v1/adcvd/check", `{"parts":[{"name":"diamond sawblade","origin":"China"}]}`)
	p := out["parts"].([]any)[0].(map[string]any)
	if p["status"] != "person_must_check" || len(p["review"].([]any)) != 1 || p["matches"] != nil || !strings.Contains(p["reason"].(string), "a person must check") {
		t.Errorf("part = %v", p)
	}
}

// The case view runs it on the parts that give a name and an origin, and a
// second read of the case asks the model nothing.
func TestADCVDScopeFirstOnACase(t *testing.T) {
	calls := 0
	hs := scopeFirstHarness(t, `{"verdict":"in","lean":"in","quote":"diamond sawblades and parts thereof","reason":"x"}`, &calls)
	code, got := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, got)
	}
	ac, ok := got["adcvd_check"].(map[string]any)
	if !ok {
		t.Fatalf("adcvd_check missing: %v", got["adcvd_check"])
	}
	parts := ac["parts"].([]any)
	if len(parts) != 3 {
		t.Fatalf("parts = %v", parts)
	}
	status := func(i int) string { return parts[i].(map[string]any)["status"].(string) }
	if status(0) != "possible_exposure" || status(1) != "no_match" || status(2) != "no_match" {
		t.Errorf("statuses = %s %s %s", status(0), status(1), status(2))
	}
	before := calls
	if code, again := hs.do(t, "GET", "/v1/cases/"+got["id"].(string), ""); code != http.StatusOK || again["adcvd_check"] == nil {
		t.Fatalf("GET = %d", code)
	}
	if calls != before {
		t.Errorf("reading the case again asked the model %d more times", calls-before)
	}
}

// caseScopeHarness is a scope-first harness whose model waits on gate (when
// set) and fails while fail is set.
func caseScopeHarness(t *testing.T, calls *atomic.Int64, gate chan struct{}, fail *atomic.Bool) harness {
	return caseScopeHarnessIn(t, calls, gate, fail, nil)
}

// caseScopeHarnessIn is caseScopeHarness with the readings kept in st too.
func caseScopeHarnessIn(t *testing.T, calls *atomic.Int64, gate chan struct{}, fail *atomic.Bool, st blob.Store) harness {
	m := &llm.Fake{Respond: func(req llm.Request) (llm.Response, error) {
		calls.Add(1)
		if gate != nil {
			<-gate
		}
		if fail != nil && fail.Load() {
			return llm.Response{}, errors.New("model down")
		}
		if strings.Contains(req.System, "screen which") {
			return llm.Response{Text: `{"possible":[1]}`}, nil
		}
		return llm.Response{Text: `{"verdict":"in","lean":"in","quote":"diamond sawblades and parts thereof","reason":"x"}`}, nil
	}}
	sf, err := adcvd.NewScopeFirst(m, "gemini-4-argon")
	if err != nil {
		t.Fatal(err)
	}
	if st != nil {
		sf.SetStore(st)
	}
	return newHarnessWith(t, "substantial_transformation", func(d *Deps) {
		d.ADCVD = adcvd.NewTable("test-v1", "2026-11-27", []adcvd.Order{
			{Case: "A-570-900", Type: "AD", Country: "China", Product: "Diamond Sawblades and Parts Thereof", Status: "active", HTS: []string{"8202.39.00.00"}, ScopeText: sawScope},
		})
		d.ADCVDScopeFirst = sf
	})
}

func shortCaseScope(t *testing.T, wait, retry time.Duration) {
	w, r := adcvdCaseWait, adcvdCaseRetry
	adcvdCaseWait, adcvdCaseRetry = wait, retry
	t.Cleanup(func() { adcvdCaseWait, adcvdCaseRetry = w, r })
}

func caseADCVDStatus(t *testing.T, out map[string]any, i int) (string, string) {
	t.Helper()
	ac, ok := out["adcvd_check"].(map[string]any)
	if !ok {
		t.Fatalf("adcvd_check missing: %v", out["adcvd_check"])
	}
	p := ac["parts"].([]any)[i].(map[string]any)
	return p["status"].(string), p["reason"].(string)
}

// A case read does not wait for a slow scope-first check (#1077): it answers
// within a short wait with the part marked as still being checked, the check
// goes on in the background, and once it is done reads get it with no new
// model call.
func TestADCVDCaseReadDoesNotWaitForTheCheck(t *testing.T) {
	shortCaseScope(t, 50*time.Millisecond, time.Hour)
	var calls atomic.Int64
	gate := make(chan struct{})
	hs := caseScopeHarness(t, &calls, gate, nil)
	code, got := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, got)
	}
	id := got["id"].(string)
	for i := 0; i < 3; i++ {
		start := time.Now()
		code, out := hs.do(t, "GET", "/v1/cases/"+id, "")
		if code != http.StatusOK {
			t.Fatalf("GET = %d", code)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("read took %s while the check runs", d)
		}
		if st, why := caseADCVDStatus(t, out, 0); st != "not_checked" || why != adcvdCasePending {
			t.Errorf("read %d: part 0 = %s %q, want still being checked", i, st, why)
		}
		if st, _ := caseADCVDStatus(t, out, 2); st != "no_match" {
			t.Errorf("read %d: part 2 (no order for its country) = %s, want no_match at once", i, st)
		}
	}
	close(gate)
	var out map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, out = hs.do(t, "GET", "/v1/cases/"+id, "")
		if st, _ := caseADCVDStatus(t, out, 0); st == "possible_exposure" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("check never finished: %v", out["adcvd_check"])
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("%d model calls, want one screen and one read for all the reads together", n)
	}
	hs.do(t, "GET", "/v1/cases/"+id, "")
	if n := calls.Load(); n != 2 {
		t.Errorf("a read after the check asked the model again (%d calls)", n)
	}
}

// An answer with unread parts is served from memory without waiting, and the
// check runs again only after adcvdCaseRetry, asking just what is missing.
func TestADCVDCaseReadKeepsAPartialAnswer(t *testing.T) {
	shortCaseScope(t, time.Second, time.Hour)
	var calls atomic.Int64
	var fail atomic.Bool
	fail.Store(true)
	hs := caseScopeHarness(t, &calls, nil, &fail)
	code, got := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, got)
	}
	if st, why := caseADCVDStatus(t, got, 0); st != "not_checked" || why != adcvdCasePending {
		t.Fatalf("part 0 = %s %q, want still being checked", st, why)
	}
	id := got["id"].(string)
	before := calls.Load()
	start := time.Now()
	_, out := hs.do(t, "GET", "/v1/cases/"+id, "")
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("read of a kept partial answer took %s", d)
	}
	if st, _ := caseADCVDStatus(t, out, 0); st != "not_checked" || calls.Load() != before {
		t.Errorf("read within the retry time: %s after %d new calls, want the kept answer and none", st, calls.Load()-before)
	}
	fail.Store(false)
	adcvdCaseRetry = 0
	// The re-check starts in the background; a read that comes before it has
	// started is served the kept answer, by design. Read until it answers, so
	// a slow runner does not fail the test (#1193).
	st := ""
	for deadline := time.Now().Add(2 * time.Second); ; {
		_, out = hs.do(t, "GET", "/v1/cases/"+id, "")
		if st, _ = caseADCVDStatus(t, out, 0); st == "possible_exposure" || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st != "possible_exposure" {
		t.Errorf("after the retry time the check should run again and answer: %s", st)
	}
}

// Many reads of one case while its check runs start one check, not one each.
func TestADCVDCaseReadsShareOneCheck(t *testing.T) {
	shortCaseScope(t, 10*time.Millisecond, time.Hour)
	var calls atomic.Int64
	gate := make(chan struct{})
	hs := caseScopeHarness(t, &calls, gate, nil)
	_, got := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	id := got["id"].(string)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hs.do(t, "GET", "/v1/cases/"+id, "")
		}()
	}
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Errorf("%d model calls started by 9 reads, want the one screen of a single check", n)
	}
	close(gate)
}

// A read of a case whose check waits behind another case's does not wait.
func TestADCVDCaseReadDoesNotWaitForAQueuedCheck(t *testing.T) {
	shortCaseScope(t, time.Second, time.Hour)
	var calls atomic.Int64
	gate := make(chan struct{})
	defer close(gate)
	hs := caseScopeHarness(t, &calls, gate, nil)
	_, first := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if st, _ := caseADCVDStatus(t, first, 0); st != "not_checked" {
		t.Fatalf("first case = %s, want still being checked", st)
	}
	other := strings.Replace(adcvdCaseBody(), "diamond blade", "diamond saw blade", 1)
	start := time.Now()
	code, second := hs.do(t, "POST", "/v1/cases/predict", other)
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, second)
	}
	if d := time.Since(start); d > 700*time.Millisecond {
		t.Errorf("read of a queued case took %s", d)
	}
	if st, why := caseADCVDStatus(t, second, 0); st != "not_checked" || why != adcvdCasePending {
		t.Errorf("queued case = %s %q", st, why)
	}
}

// Only the read that starts a check waits for it; later reads of the same
// case while it runs answer at once.
func TestADCVDCaseReadWaitsOnlyWhenItStartsTheCheck(t *testing.T) {
	shortCaseScope(t, time.Second, time.Hour)
	var calls atomic.Int64
	gate := make(chan struct{})
	defer close(gate)
	hs := caseScopeHarness(t, &calls, gate, nil)
	_, got := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	start := time.Now()
	_, out := hs.do(t, "GET", "/v1/cases/"+got["id"].(string), "")
	if d := time.Since(start); d > 700*time.Millisecond {
		t.Errorf("second read of a running check took %s", d)
	}
	if st, why := caseADCVDStatus(t, out, 0); st != "not_checked" || why != adcvdCasePending {
		t.Errorf("part 0 = %s %q", st, why)
	}
}

// After a restart (a new scope reader over the same store), a case checked
// before shows its answer at once, with no model call (#1077).
func TestADCVDCaseAnswerSurvivesARestart(t *testing.T) {
	shortCaseScope(t, time.Second, time.Hour)
	st := blob.Dir{Dir: t.TempDir()}
	var calls atomic.Int64
	hs := caseScopeHarnessIn(t, &calls, nil, nil, st)
	code, got := hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if code != http.StatusCreated {
		t.Fatalf("predict = %d %v", code, got)
	}
	if st, _ := caseADCVDStatus(t, got, 0); st != "possible_exposure" {
		t.Fatalf("first check = %s", st)
	}
	if calls.Load() == 0 {
		t.Fatal("the first check asked no model")
	}

	var after atomic.Int64
	gate := make(chan struct{}) // a model call would block: the answer must come from the store
	defer close(gate)
	hs2 := caseScopeHarnessIn(t, &after, gate, nil, st)
	start := time.Now()
	code, got = hs2.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if code != http.StatusCreated {
		t.Fatalf("predict after restart = %d %v", code, got)
	}
	if st, why := caseADCVDStatus(t, got, 0); st != "possible_exposure" {
		t.Errorf("after a restart part 0 = %s %q, want the stored answer", st, why)
	}
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Errorf("read after a restart took %s", d)
	}
	if n := after.Load(); n != 0 {
		t.Errorf("%d model calls after a restart, want 0", n)
	}
}

// A stored answer is shown even while the case's own check waits behind
// another case's.
func TestADCVDQueuedCaseShowsStoredAnswers(t *testing.T) {
	t.Skip("the case harness has no privacy runtime; the scoped store is tested in TestPrivacyQueuedCaseShowsStoredAnswersAfterARestart (#1131)")
	shortCaseScope(t, time.Second, time.Hour)
	st := blob.Dir{Dir: t.TempDir()}
	var calls atomic.Int64
	hs := caseScopeHarnessIn(t, &calls, nil, nil, st)
	hs.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())

	var after atomic.Int64
	gate := make(chan struct{})
	defer close(gate)
	hs2 := caseScopeHarnessIn(t, &after, gate, nil, st)
	other := strings.Replace(adcvdCaseBody(), "diamond blade", "diamond saw blade", 1)
	if _, first := hs2.do(t, "POST", "/v1/cases/predict", other); first == nil {
		t.Fatal("no first case")
	}
	_, got := hs2.do(t, "POST", "/v1/cases/predict", adcvdCaseBody())
	if st, why := caseADCVDStatus(t, got, 0); st != "possible_exposure" {
		t.Errorf("queued case with a stored answer = %s %q", st, why)
	}
}
