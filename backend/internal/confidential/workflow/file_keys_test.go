package workflow

import (
	"context"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"strings"
	"testing"
	"time"
)

func TestDurableFileVocabulariesResealAndRestoreAfterKeyRetirement(t *testing.T) {
	dir := t.TempDir()
	p := confidential.Principal{Tenant: "tenant", Subject: "authorized-subject"}
	old := []byte(strings.Repeat("x", 32))
	next := []byte(strings.Repeat("y", 32))
	build := func(keys confidential.Keyring) (*enforce.Runtime, context.Context, *Authority) {
		t.Helper()
		cs, err := store.NewFile(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = cs.Get(context.Background(), "key-case"); errors.Is(err, store.ErrNotFound) {
			if err = cs.Put(context.Background(), store.Case{ID: "key-case", Owner: "owner", Facts: "Cotton"}); err != nil {
				t.Fatal(err)
			}
		}
		kv, err := cs.PrivacyKV()
		if err != nil {
			t.Fatal(err)
		}
		pol, _ := confidential.NewPolicy("product", 1, "processor-test", time.Minute)
		a, err := NewAuthority(kv, cs, pol, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		if err = a.Activate(context.Background()); err != nil {
			t.Fatal(err)
		}
		st, _ := txstore.New(kv)
		rt, err := enforce.New(enforce.Config{Keys: keys, Store: st, Pinger: st, Authorizer: a, Detector: confidential.NewDetector(confidential.NewNER()), Now: time.Now, Policy: pol})
		if err != nil {
			t.Fatal(err)
		}
		ctx := a.WithAccess(context.Background(), p, func(_ context.Context, h store.PrivacyHeader, _ confidential.Purpose) error {
			if h.Owner != "owner" {
				return confidential.ErrDenied
			}
			return nil
		})
		return rt, ctx, a
	}
	rt, ctx, a := build(confidential.Keyring{Current: "old", Keys: map[string][]byte{"old": old}})
	scope, err := a.Begin(ctx, p, "key-case", "source", false)
	if err != nil {
		t.Fatal(err)
	}
	original := "Contact: Tarquin Oddleigh at contact@example.test"
	var sanitized string
	_, err = rt.Service().Compile(ctx, p, scope, confidential.PurposeCustomerWorkflow, func(pr *confidential.Projector) error {
		var e error
		sanitized, e = pr.Text(confidential.FieldFree, original)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	rotated, ctx2, _ := build(confidential.Keyring{Current: "new", Keys: map[string][]byte{"old": old, "new": next}})
	if err = rotated.Service().Reseal(ctx2, p, p.Tenant, "key-case"); err != nil {
		t.Fatal(err)
	}
	current, ctx3, _ := build(confidential.Keyring{Current: "new", Keys: map[string][]byte{"new": next}})
	restored, err := current.Service().RestoreText(ctx3, p, scope, confidential.PurposeHuman, sanitized)
	if err != nil || restored != original {
		t.Fatalf("retained vocabulary did not survive retirement: %v", err)
	}
	wrong, ctx4, _ := build(confidential.Keyring{Current: "new", Keys: map[string][]byte{"new": []byte(strings.Repeat("z", 32))}})
	if _, err = wrong.Service().RestoreText(ctx4, p, scope, confidential.PurposeHuman, sanitized); !errors.Is(err, confidential.ErrInvalidKey) {
		t.Fatalf("wrong key opened retained originals: %v", err)
	}
}
