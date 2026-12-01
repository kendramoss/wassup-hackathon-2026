package httpapi

import (
	"context"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func filePrivacyHarness(t *testing.T, dir string, keys confidential.Keyring) (harness, *txstore.FileKV) {
	t.Helper()
	var kv *txstore.FileKV
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		cs, err := store.NewFile(dir)
		if err != nil {
			t.Fatal(err)
		}
		d.Cases = cs
		kv, err = cs.PrivacyKV()
		if err != nil {
			t.Fatal(err)
		}
		pol, _ := confidential.NewPolicy("product", 1, "processor-test", time.Minute)
		auth, err := workflow.NewAuthority(kv, cs, pol, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		if err = auth.Activate(context.Background()); err != nil {
			t.Fatal(err)
		}
		st, _ := txstore.New(kv)
		rt, err := enforce.New(enforce.Config{Keys: keys, Store: st, Pinger: st, Authorizer: auth, Detector: confidential.NewDetector(confidential.NewNER()), Now: time.Now, Policy: pol})
		if err != nil {
			t.Fatal(err)
		}
		d.Privacy = rt
		d.PrivacyAuthority = auth
		d.FlightKey = rt.FlightKey
		cs.SetPrivacyDeleteHook(func(ctx context.Context, id string) error {
			tenant, e := auth.Tenant(ctx, id)
			if e != nil {
				return e
			}
			if e = auth.Tombstone(ctx, id); e != nil {
				return e
			}
			if tenant != "" {
				if e = st.DeleteCase(ctx, tenant, id); e != nil {
					return e
				}
			}
			return auth.FinishDeletion(ctx, id)
		})
	})
	return hs, kv
}
func TestFileCasesSurvivePrivacyRestartRotationAndDeletion(t *testing.T) {
	dir := t.TempDir()
	old := []byte(strings.Repeat("x", 32))
	next := []byte(strings.Repeat("y", 32))
	first, _ := filePrivacyHarness(t, dir, confidential.Keyring{Current: "old", Keys: map[string][]byte{"old": old}})
	code, out := first.do(t, "POST", "/v1/cases/predict", `{"facts":"Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam woven in Thailand.","date":"2026-01-01"}`)
	if code != 201 {
		t.Fatalf("create %d %v", code, out)
	}
	id := out["id"].(string)
	persisted, err := os.ReadFile(filepath.Join(dir, ".privacy", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted), "Oddleigh") || strings.Contains(string(persisted), "contact@example.test") {
		t.Fatal("durable vocabulary contains plaintext originals")
	}
	second, _ := filePrivacyHarness(t, dir, confidential.Keyring{Current: "old", Keys: map[string][]byte{"old": old}})
	code, out = second.do(t, "GET", "/v1/cases/"+id, "")
	if code != 200 {
		t.Fatalf("restart %d %v", code, out)
	}
	rotated, kv := filePrivacyHarness(t, dir, confidential.Keyring{Current: "new", Keys: map[string][]byte{"old": old, "new": next}})
	code, out = rotated.do(t, "POST", "/v1/cases/"+id+"/ask", `{"question":"What about Thailand?"}`)
	if code != 200 {
		t.Fatalf("rotation %d %v", code, out)
	}
	if strings.Contains(stringMustJSON(out), "Oddleigh") {
		t.Fatal("restart/rotation exposed an original")
	}
	code, out = rotated.doAs(t, "DELETE", "/v1/cases/"+id, "", map[string]string{"X-Admin-Token": testAdmin})
	if code != 200 && code != 204 {
		t.Fatalf("delete %d %v", code, out)
	}
	rows, err := kv.Find(context.Background(), txstore.ColContexts, "case", id, 100)
	if err != nil || len(rows) != 0 {
		t.Fatalf("retention left vocabularies %d %v", len(rows), err)
	}
	reopened, kv2 := filePrivacyHarness(t, dir, confidential.Keyring{Current: "new", Keys: map[string][]byte{"old": old, "new": next}})
	code, _ = reopened.do(t, "GET", "/v1/cases/"+id, "")
	if code != 404 {
		t.Fatalf("deleted case revived after restart: %d", code)
	}
	st, _ := txstore.New(kv2)
	if err = st.PutContext(context.Background(), confidential.Record{Scope: confidential.Scope{Tenant: privacyPrincipal("legacy-public", "irrelevant").Tenant, Case: id, Source: "predict", SourceVersion: 1, Policy: confidential.PolicyRef{ID: "product", Version: 1}}, Revision: 1, KeyID: "new", Sealed: "not accepted"}, 0); !errors.Is(err, confidential.ErrDeleted) {
		t.Fatalf("tombstone lost on restart: %v", err)
	}
}
