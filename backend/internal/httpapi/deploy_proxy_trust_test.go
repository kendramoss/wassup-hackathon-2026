package httpapi

import (
	"bytes"
	"log/slog"
	"net"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
)

// deployedProxyCIDRs reads TRUSTED_PROXY_CIDRS from the production backend's
// --set-env-vars in deploy.yml (#1325).
func deployedProxyCIDRs(t *testing.T) []*net.IPNet {
	t.Helper()
	b, err := os.ReadFile("../../../.github/workflows/deploy.yml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`gcloud run deploy backend [\s\S]*?--set-env-vars "([^"]*)"`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no --set-env-vars for the backend in deploy.yml")
	}
	for _, kv := range strings.Split(string(m[1]), ",") {
		if v, ok := strings.CutPrefix(kv, "TRUSTED_PROXY_CIDRS="); ok {
			// One range per deploy flag value: a comma would split the variable.
			_, n, err := net.ParseCIDR(v)
			if err != nil {
				t.Fatalf("TRUSTED_PROXY_CIDRS=%q: %v", v, err)
			}
			return []*net.IPNet{n}
		}
	}
	t.Fatal("deploy.yml does not set TRUSTED_PROXY_CIDRS on the backend: every signed-out visitor shares one client key (#1270)")
	return nil
}

func TestDeployedBackendKeysVisitorsByTheFrontendsClientIP(t *testing.T) {
	cidrs := deployedProxyCIDRs(t)
	visitor := func(remote, ip string) string {
		r := httptest.NewRequest("POST", "/v1/cases/predict", nil)
		r.RemoteAddr = remote
		if ip != "" {
			r.Header.Set("X-Client-IP", ip)
		}
		return clientKeyWithProxy(r, cidrs)
	}
	// Cloud Run hands the container its requests from a link-local address.
	a, b := visitor("169.254.169.126:41000", "198.51.100.7"), visitor("169.254.169.126:41002", "203.0.113.9")
	if a != "198.51.100.7" || b != "203.0.113.9" {
		t.Fatalf("visitors behind the proxy keyed %q and %q, want their own addresses", a, b)
	}
	if got := visitor("169.254.169.126:41000", ""); got != "169.254.169.126" {
		t.Fatalf("a call without the header (the deploy smoke) keyed %q", got)
	}
	if got := visitor("192.0.2.1:5000", "198.51.100.7"); got != "192.0.2.1" {
		t.Fatalf("a caller outside the proxy range chose its own key: %q", got)
	}
}

func TestProxyTrustIsLoggedOnce(t *testing.T) {
	proxyHonouredLogged.Store(false)
	proxyIgnoredLogged.Store(false)
	t.Cleanup(func() { proxyHonouredLogged.Store(false); proxyIgnoredLogged.Store(false) })
	var buf bytes.Buffer
	_, n, _ := net.ParseCIDR("169.254.0.0/16")
	a := &api{d: Deps{Logger: slog.New(slog.NewTextHandler(&buf, nil)), TrustedProxyCIDRs: []*net.IPNet{n}}}
	for _, remote := range []string{"169.254.1.1:1", "169.254.1.2:1", "192.0.2.1:1", "192.0.2.2:1"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Client-IP", "198.51.100.7")
		a.clientKey(r)
	}
	out := buf.String()
	if strings.Count(out, "honoured") != 1 || !strings.Contains(out, "proxy_range=169.254.0.0/16") {
		t.Errorf("want one honoured line for 169.254.0.0/16:\n%s", out)
	}
	if strings.Count(out, "ignored") != 1 || !strings.Contains(out, "proxy_range=192.0.0.0/16") {
		t.Errorf("want one ignored line for 192.0.0.0/16:\n%s", out)
	}
	for _, addr := range []string{"198.51.100.7", "169.254.1.1", "192.0.2.1"} {
		if strings.Contains(out, addr) {
			t.Errorf("logged an address, %s:\n%s", addr, out)
		}
	}
	// The production policy keeps both lines and the range.
	var safe bytes.Buffer
	h, err := logsafe.NewHandler(slog.NewTextHandler(&safe, nil), logsafe.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	b := &api{d: Deps{Logger: slog.New(h), TrustedProxyCIDRs: []*net.IPNet{n}}}
	proxyHonouredLogged.Store(false)
	proxyIgnoredLogged.Store(false)
	for _, remote := range []string{"169.254.1.1:1", "[2001:db8::1]:1"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Client-IP", "198.51.100.7")
		b.clientKey(r)
	}
	if got := safe.String(); strings.Contains(got, "masked") || !strings.Contains(got, "169.254.0.0/16") || !strings.Contains(got, "2001:db8::/32") {
		t.Errorf("production log policy changed the lines:\n%s", got)
	}
}
