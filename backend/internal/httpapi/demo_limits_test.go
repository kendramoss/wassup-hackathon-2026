package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/spend"
)

func TestVerifiedUsersHaveSeparateClientLimitsBehindOneProxy(t *testing.T) {
	alice := identity{email: "alice@example.com", owner: userOwner("alice@example.com")}
	bob := identity{email: "bob@example.com", owner: userOwner("bob@example.com")}
	a := principalReq(nil, nil, &alice)
	b := principalReq(nil, nil, &bob)
	a.RemoteAddr, b.RemoteAddr = "192.0.2.1:9000", "192.0.2.1:9000"
	ka, kb := clientKeyWithProxy(a, nil), clientKeyWithProxy(b, nil)
	if ka == kb || strings.Contains(ka, alice.email) {
		t.Fatalf("verified identities must have distinct opaque keys: %q %q", ka, kb)
	}
	a.RemoteAddr = "192.0.2.2:9000"
	if got := clientKeyWithProxy(a, nil); got != ka {
		t.Fatalf("same user changed bucket with IP: %q != %q", got, ka)
	}
	limiter := newLimiter(Limits{LightPerMin: 1})
	if ok, _ := limiter.allow(ka, light); !ok {
		t.Fatal("first user refused")
	}
	if ok, _ := limiter.allow(kb, light); !ok {
		t.Fatal("second user shared first user's bucket")
	}
}

func TestClientIdentityKeepsAPIKeyPriorityAndIgnoresUnverifiedHeaders(t *testing.T) {
	id := identity{email: "alice@example.com", owner: userOwner("alice@example.com")}
	r := principalReq(nil, &apikey.Key{ID: "test-key"}, &id)
	if got := clientKeyWithProxy(r, nil); got != "apikey:test-key" {
		t.Fatalf("API key lost its scope: %q", got)
	}
	r = principalReq(map[string]string{"X-User-Email": "alice@example.com", "X-Visitor-ID": "abcdefghijklmnop", "X-Client-IP": "198.51.100.3"}, nil, nil)
	r.RemoteAddr = "192.0.2.1:9000"
	if got := clientKeyWithProxy(r, nil); got != "192.0.2.1" {
		t.Fatalf("unverified headers selected a bucket: %q", got)
	}
}

// #1264: one seven-country check from a signed-in user fits the default
// per-user limits, while the global bucket still caps the site.
func TestDefaultLimitsFitSevenCountryCheck(t *testing.T) {
	if DefaultLimits.MaxInFlight < 7 || DefaultLimits.LightPerMin < 14 {
		t.Fatalf("defaults refuse a seven-country check: %+v", DefaultLimits)
	}
	if DefaultLimits.GlobalPerMin <= 0 {
		t.Fatal("global rate cap must stay on")
	}
	alice := clientKeyWithProxy(principalReq(nil, nil, &identity{email: "alice@example.com", owner: userOwner("alice@example.com")}), nil)
	l := newLimiter(DefaultLimits)
	for i := 0; i < 7; i++ {
		if ok, _ := l.allow(alice, light); !ok {
			t.Fatalf("country %d of 7 refused", i+1)
		}
	}
	f := newInflight(DefaultLimits.MaxInFlight)
	for i := 0; i < 7; i++ {
		if !f.acquire(alice) {
			t.Fatalf("country %d of 7 refused as in flight", i+1)
		}
	}
}

// #1270: each signed-in user has their own share of the daily spend cap, so
// one user's spending does not refuse everyone behind the same proxy, and
// the overall cap still refuses all once reached.
func TestSignedInUsersHaveSeparateSpendShares(t *testing.T) {
	ka := clientKeyWithProxy(principalReq(nil, nil, &identity{email: "alice@example.com", owner: userOwner("alice@example.com")}), nil)
	kb := clientKeyWithProxy(principalReq(nil, nil, &identity{email: "bob@example.com", owner: userOwner("bob@example.com")}), nil)
	m := spend.New(spend.NewMemory(), 10).WithClientShare(0.25)
	ctx := context.Background()
	m.Add(spend.WithClient(ctx, ka), 2.6)
	if over, _, _ := m.ClientOver(ctx, ka); !over {
		t.Fatal("alice over her share was not refused")
	}
	if over, _, _ := m.ClientOver(ctx, kb); over {
		t.Fatal("bob refused on alice's spending")
	}
	m.Add(spend.WithClient(ctx, kb), 2)
	m.Add(spend.WithClient(ctx, "user:other"), 6)
	if over, _ := m.Over(ctx); !over {
		t.Fatal("overall daily cap no longer refuses")
	}
}
