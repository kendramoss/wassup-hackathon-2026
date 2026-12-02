package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// examplePendingTTL is the life of a page whose AD/CVD reading has not
// finished: some examples always have a part left to read, so the page is
// kept briefly rather than rebuilt on every open.
const examplePendingTTL = 2 * time.Minute

// exampleTTL bounds how long a pinned example page is served from memory. The
// key already changes with every edit, so this only refreshes read-time parts
// (the AD/CVD scope reading, calibration) that can change without one.
const exampleTTL = 15 * time.Minute

// exampleCache holds the rendered page of each pinned example, as every
// browser reader without admin rights sees it (#1235, #1236): building one
// compiles the case's privacy projection and runs the AD/CVD scope check.
type exampleCache struct {
	mu      sync.Mutex
	pages   map[string]examplePage
	locks   map[string]*sync.Mutex
	warming bool
}

type examplePage struct {
	key    string
	at     time.Time
	ttl    time.Duration
	header http.Header
	body   []byte
}

type pageRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (p *pageRecorder) Header() http.Header { return p.header }
func (p *pageRecorder) WriteHeader(status int) {
	if p.status == 0 {
		p.status = status
	}
}
func (p *pageRecorder) Write(b []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return p.body.Write(b)
}

func (c *exampleCache) lock(id string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.locks == nil {
		c.locks = map[string]*sync.Mutex{}
	}
	if c.locks[id] == nil {
		c.locks[id] = &sync.Mutex{}
	}
	return c.locks[id]
}

func (c *exampleCache) get(id, key string, now time.Time) (examplePage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.pages[id]
	return p, ok && p.key == key && now.Sub(p.at) < p.ttl
}

func (c *exampleCache) put(id string, p examplePage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pages == nil {
		c.pages = map[string]examplePage{}
	}
	c.pages[id] = p
}

// exampleKey changes whenever the stored example does.
func (a *api) exampleKey(ctx context.Context, id string) (string, bool) {
	c, err := a.d.Cases.Get(ctx, id)
	if err != nil || !c.Pinned {
		return "", false
	}
	return fmt.Sprintf("%d/%d", c.UpdatedAt.UnixNano(), c.PrivacySourceVersion), true
}

// serveExample answers a public example read from memory, building the page
// once per version. A page with an AD/CVD reading still in progress is kept
// for examplePendingTTL only, so a finished reading shows soon after.
func (a *api) serveExample(w http.ResponseWriter, r *http.Request, h http.HandlerFunc) {
	id := r.PathValue("id")
	key, ok := a.exampleKey(r.Context(), id)
	if !ok {
		h(w, r)
		return
	}
	l := a.examples.lock(id)
	l.Lock()
	defer l.Unlock()
	if p, ok := a.examples.get(id, key, time.Now()); ok {
		for k, v := range p.header {
			w.Header()[k] = v
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(p.body)
		return
	}
	rec := &pageRecorder{header: http.Header{}}
	h(rec, r)
	if rec.status == http.StatusOK {
		ttl := exampleTTL
		if bytes.Contains(rec.body.Bytes(), []byte(adcvdCasePending)) {
			ttl = examplePendingTTL
		}
		a.examples.put(id, examplePage{key: key, at: time.Now(), ttl: ttl, header: rec.header.Clone(), body: rec.body.Bytes()})
	}
	for k, v := range rec.header {
		w.Header()[k] = v
	}
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	w.WriteHeader(rec.status)
	_, _ = w.Write(rec.body.Bytes())
}

// warmExamples builds the pages of the listed examples in the background, one
// at a time, so the first click after the Examples list loads is answered
// from memory.
func (a *api) warmExamples(ids []string) {
	if a.d.Privacy == nil || len(ids) == 0 {
		return
	}
	a.examples.mu.Lock()
	if a.examples.warming {
		a.examples.mu.Unlock()
		return
	}
	a.examples.warming = true
	a.examples.mu.Unlock()
	go func() {
		defer func() {
			a.examples.mu.Lock()
			a.examples.warming = false
			a.examples.mu.Unlock()
		}()
		for _, id := range ids {
			ctx, cancel := context.WithTimeout(context.Background(), basicDeadline)
			if key, ok := a.exampleKey(ctx, id); ok {
				if _, ok := a.examples.get(id, key, time.Now()); !ok {
					r, err := http.NewRequestWithContext(ctx, http.MethodGet, "/v1/cases/"+id, nil)
					if err == nil {
						r.Pattern = "GET /v1/cases/{id}"
						r.SetPathValue("id", id)
						if a.publicExampleCase(r) {
							a.serveExample(&pageRecorder{header: http.Header{}}, r, a.getCase)
						}
					}
				}
			}
			cancel()
		}
	}()
}
