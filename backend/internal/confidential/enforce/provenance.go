package enforce

import (
	"container/list"
	"crypto/sha256"
	"sync"
	"time"
)

// provenance remembers the protocol metadata (tool call ID, name, provider
// thought signature) that a guarded provider answered with, per case-version
// context and recipient. Only protocol metadata with such a record is allowed
// to pass unchanged into a later request: a signature or ID that this process
// never received from the configured processor for THIS context (old, legacy
// or hand-made) cannot smuggle content past minimization.
//
// The record lives in this process, which is also where the tool loop that
// replays it runs. After a restart or on another instance an old signature is
// simply unproven and the request is refused, never trusted.
type provenance struct {
	mu        sync.Mutex
	recipient string
	ttl       time.Duration
	max       int
	now       func() time.Time
	seen      map[[32]byte]*list.Element // value: provEntry
	order     *list.List                 // oldest first; exactly one element per live key
}

type provEntry struct {
	key [32]byte
	at  time.Time
}

func newProvenance(recipient string, now func() time.Time) *provenance {
	return &provenance{recipient: recipient, ttl: 2 * time.Hour, max: 16384, now: now, seen: map[[32]byte]*list.Element{}, order: list.New()}
}

func (p *provenance) key(ns, name, id string, sig []byte) [32]byte {
	h := sha256.New()
	for _, s := range []string{ns, p.recipient, name, id} {
		h.Write([]byte{byte(len(s) >> 8), byte(len(s))})
		h.Write([]byte(s))
	}
	h.Write(sig)
	var k [32]byte
	copy(k[:], h.Sum(nil))
	return k
}

// record notes one answered tool call.
func (p *provenance) record(ns, name, id string, sig []byte) {
	if id == "" && len(sig) == 0 {
		return
	}
	k := p.key(ns, name, id, sig)
	p.mu.Lock()
	defer p.mu.Unlock()
	if el, ok := p.seen[k]; ok {
		el.Value = provEntry{key: k, at: p.now()}
		p.order.MoveToBack(el)
		return
	}
	p.seen[k] = p.order.PushBack(provEntry{key: k, at: p.now()})
	for p.order.Len() > p.max {
		front := p.order.Front()
		delete(p.seen, front.Value.(provEntry).key)
		p.order.Remove(front)
	}
}

// has reports whether the exact (context, recipient, name, id, signature)
// was answered by the provider and has not expired.
func (p *provenance) has(ns, name, id string, sig []byte) bool {
	if id == "" && len(sig) == 0 {
		return false
	}
	k := p.key(ns, name, id, sig)
	p.mu.Lock()
	defer p.mu.Unlock()
	el, ok := p.seen[k]
	if !ok {
		return false
	}
	if p.now().Sub(el.Value.(provEntry).at) > p.ttl {
		delete(p.seen, k)
		p.order.Remove(el)
		return false
	}
	return true
}
