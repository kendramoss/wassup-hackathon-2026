package enforce

import (
	"testing"
	"time"
)

func TestProvenanceExpiryAndRerecordKeepOrderingBounded(t *testing.T) {
	now := time.Unix(1000, 0)
	p := newProvenance("r", func() time.Time { return now })
	p.max = 3
	for _, id := range []string{"a", "b", "c"} {
		p.record("ns", "tool", id, []byte(id))
	}
	now = now.Add(3 * time.Hour)
	if p.has("ns", "tool", "a", []byte("a")) {
		t.Fatal("a must have expired")
	}
	p.record("ns", "tool", "a", []byte("a"))
	if !p.has("ns", "tool", "a", []byte("a")) {
		t.Fatal("a re-recorded entry must not be evicted by a stale ordering record")
	}
	for i := 0; i < 20; i++ {
		p.record("ns", "tool", string(rune('d'+i)), nil)
	}
	if len(p.seen) > 3 || p.order.Len() > 3 {
		t.Fatalf("provenance must stay bounded: %d entries, %d order records", len(p.seen), p.order.Len())
	}
}
