package verifier

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
)

// Panel gives checks that land near the plan bar two second opinions from
// different views (D83). The views start with the first check. A check
// outside [Low, High) is returned as it is; the views' answers are not used.
// Inside, the panel keeps the majority on precedent support (a tie goes
// against support), the median confidence of that majority, and the citations
// of the run with that confidence. A counter-ruling found by any view is
// kept, so a skeptic's find is never lost. With the seed (D76) a repeat of
// the same prompt mostly agrees with itself; different views search
// differently, so they add evidence.
type Panel struct {
	first     Checker
	views     []Checker
	low, high float64
}

// NewPanel wraps first with views that start at the same time. Their answers
// are used only when the first confidence is in [low, high).
func NewPanel(first Checker, views []Checker, low, high float64) *Panel {
	return &Panel{first: first, views: views, low: low, high: high}
}

// Verify starts the first check and the views together, and waits for every
// one of them before returning. The returned verdict matches the old rule:
// the first result, unless its confidence is in [low, high), in which case
// the views join it and the majority is kept. Waiting, even when the views
// are discarded, keeps their model calls inside this check.
func (p *Panel) Verify(ctx context.Context, t Task) (Result, error) {
	// Views share one pre-fetch. A check with no views still fetches inside Verify.
	ctx = WithSharedPrefetch(ctx)
	if len(p.views) == 0 {
		return p.first.Verify(ctx, t)
	}
	type outcome struct {
		r   Result
		err error
	}
	firstCh := make(chan outcome, 1)
	go func() {
		r, err := p.first.Verify(ctx, t)
		firstCh <- outcome{r, err}
	}()
	results := make([]Result, len(p.views))
	errs := make([]error, len(p.views))
	var wg sync.WaitGroup
	for i, v := range p.views {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = v.Verify(ctx, t)
		}()
	}
	fr := <-firstCh
	wg.Wait()
	if fr.err != nil {
		return fr.r, fr.err
	}
	r := fr.r
	c := r.Verdict.Confidence
	if c < p.low || c >= p.high {
		return r, nil
	}
	runs := []Result{r}
	total := r
	for i, x := range results {
		total.ModelCalls += x.ModelCalls
		total.Steps = append(total.Steps, x.Steps...)
		total.Usage.InputTokens += x.Usage.InputTokens
		total.Usage.OutputTokens += x.Usage.OutputTokens
		total.Usage.TotalTokens += x.Usage.TotalTokens
		total.ToolErrors += x.ToolErrors
		total.FallbackCalls += x.FallbackCalls
		if errs[i] == nil {
			runs = append(runs, x)
		}
	}
	var yes, no []Result
	counter := ""
	var counterProof *Proof
	for _, x := range runs {
		if x.Verdict.PrecedentSupported {
			yes = append(yes, x)
		} else {
			no = append(no, x)
		}
		if counter == "" && x.Verdict.CounterRuling != "" {
			counter, counterProof = x.Verdict.CounterRuling, x.Proof
		}
	}
	group := no
	if len(yes) > len(no) {
		group = yes
	}
	sort.SliceStable(group, func(i, j int) bool { return group[i].Verdict.Confidence < group[j].Verdict.Confidence })
	best := group[(len(group)-1)/2] // median; the lower one of an even pair
	if best.Verdict.CounterRuling == "" && counter != "" {
		// A counter from another lane is kept only with that lane's validated
		// proof for the same task bounds, merged in; otherwise it is dropped.
		if bp, cp := best.Proof, counterProof; bp != nil && cp != nil && bp.Epoch == cp.Epoch && bp.Before == cp.Before &&
			slices.Equal(bp.Exclude, cp.Exclude) && slices.Contains(cp.Eligible, counter) {
			merged := *bp
			merged.Eligible = slices.Clone(bp.Eligible)
			if !slices.Contains(merged.Eligible, counter) {
				merged.Eligible = append(merged.Eligible, counter)
				slices.Sort(merged.Eligible)
			}
			best.Proof = &merged
			best.Verdict.CounterRuling = counter
		}
	}
	best.ModelCalls, best.Steps, best.Usage, best.ToolErrors, best.FallbackCalls = total.ModelCalls, total.Steps, total.Usage, total.ToolErrors, total.FallbackCalls
	best.Verdict.Agreement = fmt.Sprintf("%d/%d", len(group), len(runs))
	return best, nil
}
