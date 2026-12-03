package verifier

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestPrefetchQueriesIncludeChangeFactsHeadingAndTarget(t *testing.T) {
	tk := Task{
		FactsA: "Motor housing HTS 8501.10 made in China for a heat gun.",
		FactsB: "Motor housing HTS 8501.10 assembled in Thailand for a heat gun.",
		Target: "Thailand",
	}
	qs := prefetchQueries(tk)
	if len(qs) < 4 {
		t.Fatalf("queries = %q", qs)
	}
	if qs[0] != changeQuery(tk.FactsA, tk.FactsB) {
		t.Fatalf("first query = %q", qs[0])
	}
	joined := strings.Join(qs, "\n")
	if !strings.Contains(joined, "8501.10") || !strings.Contains(strings.ToLower(joined), "thailand") {
		t.Fatalf("heading or target missing: %q", qs)
	}
}

func TestMergePrefetchSkipsSupersededAndKeepsOrder(t *testing.T) {
	groups := [][]Hit{
		{{ID: "N1"}, {ID: "N2", Superseded: "revoked by H9"}},
		{{ID: "N1"}, {ID: "N3"}},
	}
	got := mergePrefetchHits(groups, time.Time{}, 5)
	if len(got) != 2 || got[0].ID != "N1" || got[1].ID != "N3" {
		t.Fatalf("merged = %+v", got)
	}
}

func TestDecisiveExcerptKeepsTheHolding(t *testing.T) {
	full := "[N1 | 2024-01-01] lamp\nFACTS: a long parts list that does not decide origin.\nCBP ANALYSIS AND HOLDING: The country of origin is Thailand because assembly was a substantial transformation."
	got := decisiveExcerpt(full, 500)
	if !strings.Contains(got, "country of origin is Thailand") || !strings.HasPrefix(got, "[N1") {
		t.Fatalf("excerpt = %q", got)
	}
}

func TestPrefetchAnswersFromTheFetchedRulings(t *testing.T) {
	f, reqs := scripted(llm.Response{Text: `{"origin_a":"China","origin_b":"Thailand","changes_origin":true,"supporting_ruling":"N350001","confidence":0.96,"reasoning":"Like N350001."}`})
	s := &fakeSearch{}
	res, err := New(f, s, Options{Model: "m", MaxToolCalls: 6, Prompt: "v2", Prefetch: true}).Verify(context.Background(), task())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Verdict.PrecedentSupported || res.Verdict.SupportingRuling != "N350001" || res.ModelCalls != 1 {
		t.Fatalf("verdict %+v calls %d", res.Verdict, res.ModelCalls)
	}
	if len(s.queries) < 3 || len(s.reads) == 0 {
		t.Fatalf("searches %d reads %v", len(s.queries), s.reads)
	}
	msg := (*reqs)[0].Messages[0].Content
	if !strings.Contains(msg, "SEARCH RESULTS (run for you)") || !strings.Contains(msg, "RULING N350001") {
		t.Fatalf("prompt missing the fetch: %s", msg)
	}
	if !strings.Contains((*reqs)[0].System, "at most 2 more times") {
		t.Fatalf("system = %s", (*reqs)[0].System)
	}
	if res.Verdict.Trace.PromptVersion != PromptVersion2+"+prefetch" {
		t.Fatalf("version = %s", res.Verdict.Trace.PromptVersion)
	}
}

func TestPrefetchAllowsOnlyTwoFollowUps(t *testing.T) {
	var turn int
	f := &llm.Fake{Respond: func(r llm.Request) (llm.Response, error) {
		turn++
		if len(r.Tools) == 0 {
			return llm.Response{Text: `{"origin_a":"China","origin_b":"China","changes_origin":false,"confidence":0.7,"reasoning":"followed up"}`}, nil
		}
		return llm.Response{ToolCalls: []llm.ToolCall{call("c", "search_rulings", `{"query":"again"}`)}}, nil
	}}
	s := &fakeSearch{}
	before := 0
	res, err := New(f, s, Options{Model: "m", MaxToolCalls: 6, Prompt: "v2", Prefetch: true}).Verify(context.Background(), task())
	if err != nil {
		t.Fatal(err)
	}
	before = len(prefetchQueries(task()))
	extra := len(s.queries) - before
	if extra != 2 || res.Verdict.PrecedentSupported {
		t.Fatalf("follow-up searches = %d (want 2), queries %d prefetch %d, %+v", extra, len(s.queries), before, res.Verdict)
	}
}

func TestPanelViewsShareOnePrefetch(t *testing.T) {
	f, _ := scripted(llm.Response{Text: `{"origin_a":"China","origin_b":"Thailand","changes_origin":true,"supporting_ruling":"N350001","confidence":0.96,"reasoning":"x"}`})
	s := &fakeSearch{}
	p := NewWithPanel(f, s, Options{Model: "m", MaxToolCalls: 6, Prompt: "v2", Prefetch: true}, true, 0.89, 0.95)
	res, err := p.Verify(context.Background(), task())
	if err != nil {
		t.Fatal(err)
	}
	want := len(prefetchQueries(task()))
	if len(s.queries) != want {
		t.Fatalf("searches = %d, want one fetch of %d", len(s.queries), want)
	}
	if res.Verdict.Confidence != 0.96 || res.Verdict.Agreement != "" {
		t.Fatalf("outside the band should keep the first verdict: %+v", res.Verdict)
	}
}
