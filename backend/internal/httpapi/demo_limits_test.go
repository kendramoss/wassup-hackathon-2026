package httpapi

import (
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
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
