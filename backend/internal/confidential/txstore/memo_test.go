package txstore

import (
	"context"
	"testing"
)

func TestReadMemoServesRepeatReadsAndForgetsWrittenCollections(t *testing.T) {
	base := NewMemKV()
	kv := Memoized(base)
	plain := context.Background()
	if err := base.RunTx(plain, func(tx Tx) error {
		_ = tx.Set("a", "1", Doc{"v": int64(1)})
		return tx.Set("b", "1", Doc{"v": int64(1)})
	}); err != nil {
		t.Fatal(err)
	}
	ctx := WithReadMemo(plain)
	read := func(col string) any { d, _, _ := kv.Get(ctx, col, "1"); return d["v"] }
	read("a")
	read("b")
	_ = base.RunTx(plain, func(tx Tx) error {
		_ = tx.Set("a", "1", Doc{"v": int64(2)})
		return tx.Set("b", "1", Doc{"v": int64(2)})
	})
	if read("a") != int64(1) || read("b") != int64(1) {
		t.Fatal("a repeat read inside one view went back to the store")
	}
	if d, _, _ := kv.Get(plain, "a", "1"); d["v"] != int64(2) {
		t.Fatal("a read without a memo was served from one")
	}
	if err := kv.RunTx(ctx, func(tx Tx) error { return tx.Set("a", "2", Doc{}) }); err != nil {
		t.Fatal(err)
	}
	if read("a") != int64(2) {
		t.Fatal("a write did not forget its collection")
	}
	if read("b") != int64(1) {
		t.Fatal("a write forgot a collection it did not write")
	}
}
