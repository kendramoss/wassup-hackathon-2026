package enforce

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/oauth2/google"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// The privacy key is a DEDICATED secret. It is never an audit, session,
// webhook or admin key.
//
// Resolution (first match wins):
//
//  1. PRIVACY_KEYRING: JSON {"current":"k1","keys":{"k1":"<base64>"}} for
//     rotation (development and tests; a deploy command that replaces the
//     environment drops it).
//  2. PRIVACY_KEY: one base64 key of at least 32 bytes. Its id is derived from
//     the key ("kf-" + a SHA-256 fingerprint prefix), so a different value is
//     always a different id; PRIVACY_KEY_ID is refused with a bare key.
//  3. Secret Manager, which survives a deploy that replaces env variables and
//     secret mappings: the resource named by PRIVACY_KEY_SECRET, or, on Cloud
//     Run, the convention projects/$GOOGLE_CLOUD_PROJECT/secrets/
//     origin-proof-privacy-key/versions/latest, read with the service
//     account's own credentials. The payload is either a keyring JSON as in
//     (1) or one base64 key.
//
// Rotation is keyring-based and only keyring-based. Overwriting a bare key
// with a new value does NOT preserve old data: records sealed under the old
// key report an unloaded key (confidential.ErrInvalidKey) and cannot be read.
// To rotate: publish a keyring JSON holding the old and the new key under
// DISTINCT ids with "current" naming the new one, run Service.Reseal for every
// case, and only then drop the old key. A keyring that repeats an id or puts
// the same key material under two ids is refused as ambiguous.
//
// Missing, unreadable, short or malformed keys return ErrNotProvisioned (or a
// typed variant); there is no generated, derived or fallback key.
const (
	// DefaultSecretName is the convention secret ID inside the project.
	DefaultSecretName = "origin-proof-privacy-key"
	minKeyBytes       = 32
)

// ErrNotProvisioned means no usable privacy key exists yet. Starting the
// server in this state is refused; it is not a degraded mode.
var ErrNotProvisioned = errors.New("privacy: no dedicated privacy key is provisioned")

// ErrBadKey means a key source exists but its content is unusable.
var ErrBadKey = errors.New("privacy: the privacy key material is invalid")

// SecretReader reads one secret version's payload.
type SecretReader interface {
	Access(ctx context.Context, resource string) ([]byte, error)
}

// KeySource is where ResolveKeyring looks.
type KeySource struct {
	Getenv  func(string) string
	Secrets SecretReader // nil: Secret Manager through application-default credentials, built lazily
}

var secretRE = regexp.MustCompile(`^projects/[A-Za-z0-9._\-]+/secrets/[A-Za-z0-9_\-]+/versions/(?:latest|[0-9]+)$`)
var projectRE = regexp.MustCompile(`^[A-Za-z0-9._\-]{1,128}$`)

// ResolveKeyring finds the privacy keyring. Errors never contain key
// material, secret names, project IDs or credential paths.
func (s KeySource) ResolveKeyring(ctx context.Context) (confidential.Keyring, error) {
	env := s.Getenv
	if env == nil {
		env = func(string) string { return "" }
	}
	if v := strings.TrimSpace(env("PRIVACY_KEYRING")); v != "" {
		return parseKeyring([]byte(v))
	}
	if v := strings.TrimSpace(env("PRIVACY_KEY")); v != "" {
		return parseKeyring([]byte(v), strings.TrimSpace(env("PRIVACY_KEY_ID")) != "")
	}
	resource := strings.TrimSpace(env("PRIVACY_KEY_SECRET"))
	if resource == "" && env("K_SERVICE") != "" {
		if p := strings.TrimSpace(env("GOOGLE_CLOUD_PROJECT")); projectRE.MatchString(p) {
			resource = "projects/" + p + "/secrets/" + DefaultSecretName + "/versions/latest"
		}
	}
	if resource == "" {
		return confidential.Keyring{}, ErrNotProvisioned
	}
	if !secretRE.MatchString(resource) {
		return confidential.Keyring{}, fmt.Errorf("%w: the secret reference is malformed", ErrBadKey)
	}
	r := s.Secrets
	if r == nil {
		sm, err := NewSecretManager(ctx)
		if err != nil {
			return confidential.Keyring{}, ErrNotProvisioned
		}
		r = sm
	}
	payload, err := r.Access(ctx, resource)
	if err != nil {
		return confidential.Keyring{}, ErrNotProvisioned
	}
	return parseKeyring(bytes.TrimSpace(payload), strings.TrimSpace(env("PRIVACY_KEY_ID")) != "")
}

var keyIDRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:\-]{0,31}$`)

// parseKeyring reads a keyring JSON or one bare key. idGiven reports an
// explicit PRIVACY_KEY_ID, which a bare key refuses.
func parseKeyring(raw []byte, idGiven ...bool) (confidential.Keyring, error) {
	if bytes.HasPrefix(raw, []byte("{")) {
		return parseRing(raw)
	}
	if len(idGiven) > 0 && idGiven[0] {
		return confidential.Keyring{}, fmt.Errorf("%w: a bare key takes no explicit id; rotate with a keyring", ErrBadKey)
	}
	k, err := decodeKey(string(raw))
	if err != nil {
		return confidential.Keyring{}, fmt.Errorf("%w: the key is malformed", ErrBadKey)
	}
	sum := sha256.Sum256(k)
	id := "kf-" + hex.EncodeToString(sum[:6])
	return confidential.Keyring{Current: id, Keys: map[string][]byte{id: k}}, nil
}

func parseRing(raw []byte) (confidential.Keyring, error) {
	var in struct {
		Current string          `json:"current"`
		Keys    json.RawMessage `json:"keys"`
	}
	bad := func(why string) (confidential.Keyring, error) {
		return confidential.Keyring{}, fmt.Errorf("%w: %s", ErrBadKey, why)
	}
	if err := json.Unmarshal(raw, &in); err != nil || in.Current == "" || len(in.Keys) == 0 {
		return bad("the keyring is malformed")
	}
	dec := json.NewDecoder(bytes.NewReader(in.Keys))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return bad("the keyring is malformed")
	}
	kr := confidential.Keyring{Current: in.Current, Keys: map[string][]byte{}}
	seen := map[string]string{} // material fingerprint -> id
	for dec.More() {
		tok, err := dec.Token()
		id, isStr := tok.(string)
		if err != nil || !isStr || !keyIDRE.MatchString(id) {
			return bad("a keyring entry is malformed")
		}
		var b64 string
		if err := dec.Decode(&b64); err != nil {
			return bad("a keyring entry is malformed")
		}
		if _, dup := kr.Keys[id]; dup {
			return bad("a key id is repeated")
		}
		k, err := decodeKey(b64)
		if err != nil {
			return bad("a keyring entry is malformed")
		}
		sum := sha256.Sum256(k)
		fp := hex.EncodeToString(sum[:])
		if other, dup := seen[fp]; dup {
			return bad("keys " + other + " and " + id + " hold the same material")
		}
		seen[fp] = id
		kr.Keys[id] = k
	}
	if _, ok := kr.Keys[kr.Current]; !ok {
		return bad("the current key is not in the keyring")
	}
	return kr, nil
}

func decodeKey(b64 string) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		k, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(b64))
	}
	if err != nil || len(k) < minKeyBytes {
		return nil, ErrBadKey
	}
	return k, nil
}

// SecretManager reads Secret Manager through its REST API with
// application-default credentials. The service account needs
// roles/secretmanager.secretAccessor on the one privacy secret.
type SecretManager struct {
	Client  *http.Client
	BaseURL string // https://secretmanager.googleapis.com/v1 unless set
}

// NewSecretManager builds the reader with application-default credentials.
func NewSecretManager(ctx context.Context) (*SecretManager, error) {
	c, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/cloud-platform")
	if err != nil {
		return nil, ErrNotProvisioned
	}
	return &SecretManager{Client: c}, nil
}

// Access implements SecretReader.
func (m *SecretManager) Access(ctx context.Context, resource string) ([]byte, error) {
	base := m.BaseURL
	if base == "" {
		base = "https://secretmanager.googleapis.com/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+resource+":access", nil)
	if err != nil {
		return nil, ErrNotProvisioned
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, ErrNotProvisioned
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil, ErrNotProvisioned
	}
	var out struct {
		Payload struct {
			Data string `json:"data"`
		} `json:"payload"`
	}
	if json.Unmarshal(body, &out) != nil {
		return nil, ErrNotProvisioned
	}
	raw, err := base64.StdEncoding.DecodeString(out.Payload.Data)
	if err != nil {
		return nil, ErrNotProvisioned
	}
	return raw, nil
}
