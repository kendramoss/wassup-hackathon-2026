package confidential

import (
	"crypto/sha256"
	"strconv"
	"testing"
)

func regionKeyOf(i int) [32]byte { return sha256.Sum256([]byte("region-" + strconv.Itoa(i))) }

// The registry is bounded by bytes per scope and in total; the oldest entry
// goes first and a lookup keeps an entry fresh.
func TestTypedRegistryIsByteBoundedPerScopeAndInTotalWithLRU(t *testing.T) {
	r := newTypedRegistry(1000, 3000)
	size := 300 - typedEntryOverhead
	for i := 0; i < 20; i++ {
		r.add("a", regionKeyOf(i), size)
	}
	if _, entries, bytes := r.stats(); bytes > 1000 || entries != 3 {
		t.Fatalf("one scope exceeded its bound: %d entries, %d bytes", entries, bytes)
	}
	if r.has("a", regionKeyOf(0)) || !r.has("a", regionKeyOf(19)) {
		t.Fatal("eviction did not drop the oldest and keep the newest")
	}
	for s := 0; s < 10; s++ {
		for i := 0; i < 3; i++ {
			r.add("scope"+strconv.Itoa(s), regionKeyOf(100*s+i), size)
		}
	}
	if _, _, bytes := r.stats(); bytes > 3000 {
		t.Fatalf("the total exceeded its bound: %d bytes", bytes)
	}
	if !r.has("scope9", regionKeyOf(902)) {
		t.Fatal("the newest region was evicted")
	}
	if r.has("scope0", regionKeyOf(0)) {
		t.Fatal("the oldest scope kept its region past the total bound")
	}
	r2 := newTypedRegistry(1000, 3000)
	for i := 0; i < 3; i++ {
		r2.add("a", regionKeyOf(i), size)
	}
	r2.has("a", regionKeyOf(0))
	r2.add("a", regionKeyOf(3), size)
	if !r2.has("a", regionKeyOf(0)) || r2.has("a", regionKeyOf(1)) {
		t.Fatal("a lookup did not refresh the entry")
	}
	r3 := newTypedRegistry(1000, 3000)
	r3.add("a", regionKeyOf(1), 5000)
	if r3.has("a", regionKeyOf(1)) {
		t.Fatal("a region larger than the scope bound was registered")
	}
}

// A hash from one scope is not found in another.
func TestTypedRegistryLookupIsExactAndScoped(t *testing.T) {
	r := newTypedRegistry(1000, 3000)
	r.add("a", regionKeyOf(1), 10)
	if r.has("b", regionKeyOf(1)) || r.has("a", regionKeyOf(2)) {
		t.Fatal("a lookup matched another scope or another hash")
	}
	if !r.has("a", regionKeyOf(1)) {
		t.Fatal("the registered region was not found")
	}
}
