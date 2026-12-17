// Package iam provides a zero-dependency Go EdDSA JWT verifier, revocation check,
// RFC 6238 TOTP verifier, CSRF Origin guard, and deny-by-default RBAC middleware
// conforming to plantops/iam-kit spec/token-contract.md.
package iam

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Claims struct {
	Sub    string   `json:"sub"`
	Role   string   `json:"role"`
	Name   string   `json:"name"`
	Exp    int64    `json:"exp"`
	Sid    string   `json:"sid,omitempty"`
	AMR    []string `json:"amr,omitempty"`
	Scopes []string `json:"scopes,omitempty"`
}

type Verifier struct {
	pub     ed25519.PublicKey
	origins map[string]struct{}
	policy  map[string]map[string]struct{}

	mu      sync.RWMutex
	revoked map[string]struct{}
}

func NewVerifier(pubB64URL string, allowedOrigins []string, policy map[string][]string, revokedSIDs []string) (*Verifier, error) {
	raw, err := base64.RawURLEncoding.DecodeString(pubB64URL)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("invalid ed25519 public key")
	}
	orig := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if t := strings.ToLower(strings.TrimSpace(o)); t != "" {
			orig[t] = struct{}{}
		}
	}
	pol := make(map[string]map[string]struct{}, len(policy))
	for role, perms := range policy {
		m := make(map[string]struct{}, len(perms))
		for _, p := range perms {
			m[p] = struct{}{}
		}
		pol[role] = m
	}
	rev := make(map[string]struct{}, len(revokedSIDs))
	for _, s := range revokedSIDs {
		rev[s] = struct{}{}
	}
	return &Verifier{pub: ed25519.PublicKey(raw), origins: orig, policy: pol, revoked: rev}, nil
}

func (v *Verifier) Verify(token string, nowUnix int64) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed jwt")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("invalid jwt header")
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil || hdr.Alg != "EdDSA" {
		return nil, fmt.Errorf("unsupported alg: %s", hdr.Alg)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(v.pub, []byte(parts[0]+"."+parts[1]), sig) {
		return nil, errors.New("invalid eddsa signature")
	}
	payBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid jwt payload")
	}
	var c Claims
	if err := json.Unmarshal(payBytes, &c); err != nil {
		return nil, err
	}
	if nowUnix <= 0 {
		nowUnix = time.Now().Unix()
	}
	if c.Exp <= nowUnix {
		return nil, errors.New("token expired")
	}
	if c.Sid != "" {
		v.mu.RLock()
		_, isRev := v.revoked[c.Sid]
		v.mu.RUnlock()
		if isRev {
			return nil, errors.New("session revoked")
		}
	}
	return &c, nil
}

func (v *Verifier) CSRFAllowed(method string, hasCookie bool, origin string) bool {
	m := strings.ToUpper(method)
	if m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions || !hasCookie {
		return true
	}
	_, ok := v.origins[strings.ToLower(strings.TrimSpace(origin))]
	return ok
}

func (v *Verifier) RBACAllowed(role, permission string) bool {
	perms, ok := v.policy[role]
	if !ok {
		return false
	}
	if _, star := perms["*"]; star {
		return true
	}
	_, ok = perms[permission]
	return ok
}

func VerifyTOTP(secretB32, code string, unixTime int64) bool {
	cleaned := strings.TrimSpace(code)
	if len(cleaned) != 6 {
		return false
	}
	cleanSec := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(secretB32))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(cleanSec)
	if err != nil {
		return false
	}
	for _, delta := range []int64{-30, 0, 30} {
		t := unixTime + delta
		if t < 0 {
			t = 0
		}
		var counter [8]byte
		binary.BigEndian.PutUint64(counter[:], uint64(t/30))
		mac := hmac.New(sha1.New, key)
		mac.Write(counter[:])
		sum := mac.Sum(nil)
		off := sum[len(sum)-1] & 0x0f
		bin := (uint32(sum[off]&0x7f) << 24) | (uint32(sum[off+1]) << 16) | (uint32(sum[off+2]) << 8) | uint32(sum[off+3])
		got := fmt.Sprintf("%06d", bin%1000000)
		if subtle.ConstantTimeCompare([]byte(got), []byte(cleaned)) == 1 {
			return true
		}
	}
	return false
}

// AttachSecurityHeaders adds mandatory iam-kit response headers.
func AttachSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	w.Header().Set("Cache-Control", "no-store")
}
