package verifier

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

type stub struct {
	r     Result
	err   error
	calls int
}

func (s *stub) Verify(context.Context, Task) (Result, error) { s.calls++; return s.r, s.err }

func verdict(supported bool, conf float64, support, counter string) Result {
	var ids []string
	for _, id := range []string{support, counter} {
		if id != "" {
			ids = append(ids, id)
		}
	}
	return Result{OriginA: "China", OriginB: "Thailand", ChangesOrigin: supported, ModelCalls: 2, Proof: ProofFor(Task{}, ids...), Verdict: domain.Verdict{PrecedentSupported: supported, Confidence: conf, SupportingRuling: support, CounterRuling: counter}}
}

func TestPanelRunsOnlyNearTheBar(t *testing.T) {
	for _, c := range []float64{0.80, 0.95, 0.98} {
		first, a, b := &stub{r: verdict(true, c, "N1", "")}, &stub{}, &stub{}
		r, err := NewPanel(first, []Checker{a, b}, 0.89, 0.95).Verify(context.Background(), Task{})
		if err != nil || r.Verdict.Confidence != c || r.Verdict.Agreement != "" || r.Verdict.SupportingRuling != "N1" {
			t.Errorf("conf %v: %+v %v", c, r.Verdict, err)
		}
	}
}

// The views are in the check before the first one returns. Outside the band
// their answers are still discarded, so the verdict stays the first one.
func TestPanelStartsViewsWithTheFirstCheck(t *testing.T) {
	release := make(chan struct{})
	first := &gateStub{entered: make(chan struct{}), release: release, r: verdict(true, 0.99, "N1", "")}
	a := &gateStub{entered: make(chan struct{}), release: release, r: verdict(false, 0.10, "", "H1")}
	b := &gateStub{entered: make(chan struct{}), release: release, r: verdict(false, 0.20, "", "H2")}
	done := make(chan Result, 1)
	go func() {
		r, err := NewPanel(first, []Checker{a, b}, 0.89, 0.95).Verify(context.Background(), Task{})
		if err != nil {
			t.Errorf("verify: %v", err)
		}
		done <- r
	}()
	waitEntered(t, first.entered, a.entered, b.entered)
	close(release)
	select {
	case r := <-done:
		if r.Verdict.PrecedentSupported != true || r.Verdict.Confidence != 0.99 || r.Verdict.Agreement != "" || r.Verdict.SupportingRuling != "N1" || r.Verdict.CounterRuling != "" {
			t.Fatalf("outside the band: %+v", r.Verdict)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("panel did not return")
	}
}

type gateStub struct {
	entered chan struct{}
	release <-chan struct{}
	r       Result
	err     error
}

func (s *gateStub) Verify(ctx context.Context, _ Task) (Result, error) {
	select {
	case <-s.entered:
	default:
		close(s.entered)
	}
	select {
	case <-s.release:
		return s.r, s.err
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

func waitEntered(t *testing.T, chs ...<-chan struct{}) {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for _, ch := range chs {
		select {
		case <-ch:
		case <-timeout:
			t.Fatal("a check did not start before the first one finished")
		}
	}
}

func TestPanelMajorityMedianAndCounter(t *testing.T) {
	first := &stub{r: verdict(true, 0.90, "N1", "")}
	skeptic := &stub{r: verdict(true, 0.94, "N2", "H9")}
	product := &stub{r: verdict(true, 0.96, "N3", "")}
	r, err := NewPanel(first, []Checker{skeptic, product}, 0.89, 0.95).Verify(context.Background(), Task{})
	if err != nil || r.Verdict.Confidence != 0.94 || r.Verdict.SupportingRuling != "N2" || r.Verdict.CounterRuling != "H9" || r.Verdict.Agreement != "3/3" || r.ModelCalls != 6 {
		t.Errorf("3 supported: %+v calls %d %v", r.Verdict, r.ModelCalls, err)
	}
	product.r = verdict(false, 0.85, "", "H8")
	skeptic.r = verdict(false, 0.80, "", "")
	r, _ = NewPanel(first, []Checker{skeptic, product}, 0.89, 0.95).Verify(context.Background(), Task{})
	if r.Verdict.PrecedentSupported || r.Verdict.Agreement != "2/3" || r.Verdict.CounterRuling != "H8" {
		t.Errorf("2 against: %+v", r.Verdict)
	}
}

func TestPanelTieGoesAgainstSupportAndFailedViewsAreSkipped(t *testing.T) {
	first := &stub{r: verdict(true, 0.92, "N1", "")}
	r, _ := NewPanel(first, []Checker{&stub{r: verdict(false, 0.70, "", "")}, &stub{err: errors.New("504")}}, 0.89, 0.95).Verify(context.Background(), Task{})
	if r.Verdict.PrecedentSupported || r.Verdict.Agreement != "1/2" {
		t.Errorf("1-1 tie: %+v", r.Verdict)
	}
}

func TestPanelKeepsTheCacheKey(t *testing.T) {
	v := New(nil, nil, Options{Prompt: "v2"})
	p := NewPanel(v, []Checker{New(nil, nil, Options{Prompt: "v2", View: ViewSkeptic})}, 0.89, 0.95)
	if checkerVersion(p) != PromptVersion2 {
		t.Errorf("panel cache version = %q, want %q so stored verdicts are kept", checkerVersion(p), PromptVersion2)
	}
	if got := New(nil, nil, Options{Prompt: "v2", View: ViewSkeptic}).Version(); got != "verifier-v2-skeptic" {
		t.Errorf("view version = %q", got)
	}
	if SystemView(6, ViewSkeptic) == System2(6) || SystemView(6, ViewProduct) == System2(6) {
		t.Error("views must change the instruction")
	}
}

// A counter-ruling taken from another lane is kept only with that lane's
// validated proof for the same bounds; an unproven one is dropped.
func TestPanelDropsUnprovenCounterFromOtherLane(t *testing.T) {
	first := &stub{r: verdict(true, 0.90, "N1", "")}
	unproven := verdict(true, 0.94, "N2", "H9")
	unproven.Proof = ProofFor(Task{}, "N2") // H9 never validated
	skeptic, product := &stub{r: unproven}, &stub{r: verdict(true, 0.96, "N3", "")}
	r, _ := NewPanel(first, []Checker{skeptic, product}, 0.89, 0.95).Verify(context.Background(), Task{})
	best := r
	if best.Verdict.SupportingRuling != "N2" {
		t.Fatalf("setup: %+v", best.Verdict)
	}
	// Median lane is the skeptic (N2, own counter H9, unproven): sanitize drops it at the cache.
	// Here make the median lane counter-less so the other lane's counter is borrowed.
	skeptic.r = verdict(true, 0.94, "N2", "")
	product.r = verdict(true, 0.96, "N3", "H8")
	product.r.Proof = ProofFor(Task{}, "N3") // H8 unproven
	r, _ = NewPanel(first, []Checker{skeptic, product}, 0.89, 0.95).Verify(context.Background(), Task{})
	if r.Verdict.CounterRuling != "" {
		t.Errorf("unproven borrowed counter kept: %+v", r.Verdict)
	}
	product.r = verdict(true, 0.96, "N3", "H8") // proven
	r, _ = NewPanel(first, []Checker{skeptic, product}, 0.89, 0.95).Verify(context.Background(), Task{})
	if r.Verdict.CounterRuling != "H8" || cachedViolation(r, Task{}) != "" {
		t.Errorf("proven borrowed counter lost or unproven: %+v %s", r.Verdict, cachedViolation(r, Task{}))
	}
}
