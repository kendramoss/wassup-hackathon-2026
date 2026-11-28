package enforce

import (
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
	seen      map[[32]byte]time.Time
	order     [][32]byte
}

func newProvenance(recipient string, now func() time.Time) *provenance {
	return &provenance{recipient: recipient, ttl: 2 * time.Hour, max: 16384, now: now, seen: map[[32]byte]time.Time{}}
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
	if _, ok := p.seen[k]; !ok {
		p.order = append(p.order, k)
	}
	p.seen[k] = p.now()
	for len(p.order) > p.max {
		delete(p.seen, p.order[0])
		p.order = p.order[1:]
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
	at, ok := p.seen[k]
	if !ok {
		return false
	}
	if p.now().Sub(at) > p.ttl {
		delete(p.seen, k)
		return false
	}
	return true
}
