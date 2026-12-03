package verifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/corpus"
)

// prefetchFirstLimit is how long the first fetch-first model call may run.
// Past that, the call is cancelled and the ordinary tool loop runs. The
// prompt is unchanged, so a call that answers in time is the same check.
const prefetchFirstLimit = 45 * time.Second

// prefetchFirstHedge is when a still-running first call is sent a second
// time. The first answer back is kept and the other is cancelled.
const prefetchFirstHedge = 30 * time.Second

// errPrefetchSlow is the first fetch-first call exceeding prefetchFirstLimit
// while the check itself is still wanted. Verify then runs the ordinary loop.
var errPrefetchSlow = errors.New("verifier: prefetch call exceeded its time")

// prefetchFollowUps is how many tool calls the model may make after the
// rulings have already been fetched. Two is one search and one read, or two
// reads, then the answer.
const prefetchFollowUps = 2

// prefetchTopK is how many rulings are read before the model speaks.
const prefetchTopK = 6

// prefetchExcerpt is the rune budget for one ruling in the prompt. The
// decisive paragraphs are kept; the rest is cut so input tokens stay down.
const prefetchExcerpt = 1600

const prefetchNote = "\nPREFETCH: the searches and the closest rulings are already in the task. Use the tools at most 2 more times, and only if a ruling you need is missing. Then reply with ONLY the final JSON.\n"

type prefetchShareKey struct{}

// WithSharedPrefetch lets every check in this call, including panel views,
// reuse one fetch.
func WithSharedPrefetch(ctx context.Context) context.Context {
	if ctx.Value(prefetchShareKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, prefetchShareKey{}, &prefetchShare{calls: map[string]*prefetchCall{}})
}

type prefetchShare struct {
	mu    sync.Mutex
	calls map[string]*prefetchCall
}

type prefetchCall struct {
	done   chan struct{}
	bundle *prefetchBundle
}

type prefetchBundle struct {
	queries []string
	hits    []Hit
	reads   map[string]string
}

func (v *Verifier) attachPrefetch(ctx context.Context, t Task, exclude map[string]bool, allow func([]string), note func(Step, []string)) (string, bool) {
	if v.search == nil {
		return "", false
	}
	b := v.loadPrefetch(ctx, t, exclude)
	if b == nil || (len(b.hits) == 0 && len(b.reads) == 0) {
		return "", false
	}
	var sb strings.Builder
	sb.WriteString("\n\nSEARCH RESULTS (run for you):\n")
	sb.WriteString(formatHits(b.hits))
	allow(eligibleHits(b.hits, t.Before, exclude))
	note(Step{"search_rulings", strings.Join(b.queries, " | ")}, hitIDs(b.hits))
	for _, h := range b.hits {
		text, ok := b.reads[h.ID]
		if !ok || text == "" || text == notFound {
			continue
		}
		sb.WriteString("\n\nRULING ")
		sb.WriteString(h.ID)
		sb.WriteString(":\n")
		sb.WriteString(decisiveExcerpt(text, prefetchExcerpt))
		allow(eligibleRead(h.ID, text, t.Before, exclude))
		note(Step{"read_ruling", h.ID}, []string{h.ID})
	}
	return sb.String(), true
}

func (v *Verifier) loadPrefetch(ctx context.Context, t Task, exclude map[string]bool) *prefetchBundle {
	key := prefetchKey(t, exclude)
	share, _ := ctx.Value(prefetchShareKey{}).(*prefetchShare)
	if share == nil {
		return v.fetchPrefetch(ctx, t, exclude)
	}
	share.mu.Lock()
	if c, ok := share.calls[key]; ok {
		share.mu.Unlock()
		<-c.done
		return c.bundle
	}
	c := &prefetchCall{done: make(chan struct{})}
	share.calls[key] = c
	share.mu.Unlock()
	c.bundle = v.fetchPrefetch(ctx, t, exclude)
	close(c.done)
	return c.bundle
}

func (v *Verifier) fetchPrefetch(ctx context.Context, t Task, exclude map[string]bool) *prefetchBundle {
	queries := prefetchQueries(t)
	found := make([][]Hit, len(queries))
	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hits, err := v.search.Search(ctx, q, t.Before, exclude)
			if err != nil {
				return
			}
			found[i] = hits
		}()
	}
	wg.Wait()
	merged := mergePrefetchHits(found, t.Before, prefetchTopK)
	reads := make([]string, len(merged))
	for i, h := range merged {
		wg.Add(1)
		go func() {
			defer wg.Done()
			text, err := v.search.Read(ctx, h.ID, t.Before, exclude)
			if err != nil {
				return
			}
			reads[i] = text
		}()
	}
	wg.Wait()
	byID := map[string]string{}
	for i, h := range merged {
		if reads[i] != "" {
			byID[h.ID] = reads[i]
		}
	}
	return &prefetchBundle{queries: queries, hits: merged, reads: byID}
}

// prefetchQueries are the searches run before the model speaks. The first
// three are the change itself and each variant's opening facts. The rest
// name the moved words, the target country and a tariff heading when the
// facts state one.
func prefetchQueries(t Task) []string {
	var qs []string
	add := func(q string) {
		q = strings.TrimSpace(corpus.Truncate(q, 400))
		if q == "" {
			return
		}
		for _, have := range qs {
			if have == q {
				return
			}
		}
		qs = append(qs, q)
	}
	add(changeQuery(t.FactsA, t.FactsB))
	add(corpus.Truncate(t.FactsA, 400))
	add(corpus.Truncate(t.FactsB, 400))
	if diff := movedWords(t.FactsA, t.FactsB); diff != "" {
		add(diff + " substantial transformation origin")
	}
	if t.Target != "" {
		head := strings.Fields(t.FactsB)
		if len(head) > 8 {
			head = head[:8]
		}
		add(t.Target + " country of origin " + strings.Join(head, " "))
	}
	if h := headingQuery(t.FactsA + "\n" + t.FactsB); h != "" {
		add(h + " tariff classification origin")
	}
	return qs
}

func movedWords(a, b string) string {
	inA := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(a)) {
		inA[strings.Trim(w, ".,;:()\"'")] = true
	}
	var diff []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(b)) {
		w = strings.Trim(w, ".,;:()\"'")
		if len(w) > 3 && !inA[w] && !seen[w] {
			seen[w] = true
			diff = append(diff, w)
		}
	}
	if len(diff) > 12 {
		diff = diff[:12]
	}
	return strings.Join(diff, " ")
}

var htsCode = regexp.MustCompile(`\b\d{4}(?:\.\d{2}){1,3}\b`)

func headingQuery(facts string) string {
	return htsCode.FindString(facts)
}

func mergePrefetchHits(groups [][]Hit, before time.Time, k int) []Hit {
	var out []Hit
	seen := map[string]bool{}
	for _, hits := range groups {
		for _, h := range hits {
			if h.ID == "" || seen[h.ID] || h.Superseded != "" || (!before.IsZero() && superseded(h.ID, before)) {
				continue
			}
			seen[h.ID] = true
			out = append(out, h)
			if len(out) == k {
				return out
			}
		}
	}
	return out
}

// decisiveExcerpt keeps the header and the paragraphs that say what CBP held,
// instead of the first N characters of the whole ruling.
func decisiveExcerpt(full string, limit int) string {
	if limit <= 0 || full == "" {
		return ""
	}
	lines := strings.Split(full, "\n")
	var keep []string
	if len(lines) > 0 {
		keep = append(keep, lines[0])
	}
	for _, line := range lines[1:] {
		if decisiveLine(line) {
			keep = append(keep, strings.TrimSpace(line))
		}
	}
	if len(keep) == 1 {
		// No holding line: keep the start of the facts and of the analysis.
		keep = append(keep, corpus.Truncate(full, limit))
	}
	return corpus.Truncate(strings.Join(keep, "\n"), limit)
}

func decisiveLine(line string) bool {
	l := strings.ToLower(line)
	for _, needle := range []string{
		"holding", "we find", "country of origin", "substantial transformation",
		"not a substantial", "origin is", "determined that", "assembly",
	} {
		if strings.Contains(l, needle) {
			return true
		}
	}
	return strings.HasPrefix(strings.TrimSpace(line), "NOTE:")
}

func prefetchKey(t Task, exclude map[string]bool) string {
	h := sha256.New()
	h.Write([]byte(t.FactsA))
	h.Write([]byte{0})
	h.Write([]byte(t.FactsB))
	h.Write([]byte{0})
	h.Write([]byte(t.Target))
	h.Write([]byte{0})
	h.Write([]byte(t.Before.UTC().Format(time.RFC3339Nano)))
	h.Write([]byte{0})
	h.Write([]byte(boundKey(t.Before, exclude)))
	return hex.EncodeToString(h.Sum(nil))
}
