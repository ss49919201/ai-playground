package access

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testIssuer = "https://example.cloudflareaccess.com"
	testAud    = "aud-123"
	testEmail  = "me@example.com"
)

var testNow = time.Unix(1_800_000_000, 0)

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func sign(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	input := enc(map[string]string{"alg": "RS256", "kid": kid}) + "." + enc(claims)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func validClaims() map[string]any {
	return map[string]any{
		"iss":   testIssuer,
		"aud":   []string{testAud},
		"exp":   testNow.Add(time.Hour).Unix(),
		"nbf":   testNow.Add(-time.Minute).Unix(),
		"email": testEmail,
	}
}

type staticKeys map[string]*rsa.PublicKey

func (s staticKeys) Key(_ context.Context, kid string) (*rsa.PublicKey, error) {
	if k, ok := s[kid]; ok {
		return k, nil
	}
	return nil, ErrUnknownKey
}

func newVerifier(key *rsa.PrivateKey) *Verifier {
	return &Verifier{
		Keys:         staticKeys{"k1": &key.PublicKey},
		Issuer:       testIssuer,
		Audience:     testAud,
		AllowedEmail: testEmail,
		Now:          func() time.Time { return testNow },
	}
}

func TestVerify(t *testing.T) {
	key := newKey(t)
	other := newKey(t)

	tests := []struct {
		name    string
		token   func() string
		wantErr error
	}{
		{"正しいトークン", func() string { return sign(t, key, "k1", validClaims()) }, nil},
		{"aud が文字列でも通る", func() string {
			c := validClaims()
			c["aud"] = testAud
			return sign(t, key, "k1", c)
		}, nil},
		{"メールは大文字小文字を区別しない", func() string {
			c := validClaims()
			c["email"] = "Me@Example.com"
			return sign(t, key, "k1", c)
		}, nil},
		{"別の鍵で署名", func() string { return sign(t, other, "k1", validClaims()) }, ErrSignature},
		{"不明な kid", func() string { return sign(t, key, "k2", validClaims()) }, ErrUnknownKey},
		{"期限切れ", func() string {
			c := validClaims()
			c["exp"] = testNow.Add(-time.Second).Unix()
			return sign(t, key, "k1", c)
		}, ErrExpired},
		{"exp なし", func() string {
			c := validClaims()
			delete(c, "exp")
			return sign(t, key, "k1", c)
		}, ErrExpired},
		{"nbf が未来", func() string {
			c := validClaims()
			c["nbf"] = testNow.Add(time.Minute).Unix()
			return sign(t, key, "k1", c)
		}, ErrExpired},
		{"aud が違う", func() string {
			c := validClaims()
			c["aud"] = []string{"other"}
			return sign(t, key, "k1", c)
		}, ErrClaims},
		{"iss が違う", func() string {
			c := validClaims()
			c["iss"] = "https://evil.cloudflareaccess.com"
			return sign(t, key, "k1", c)
		}, ErrClaims},
		{"本人以外のメール", func() string {
			c := validClaims()
			c["email"] = "someone@example.com"
			return sign(t, key, "k1", c)
		}, ErrEmailNotAllow},
		{"形式が不正", func() string { return "abc.def" }, ErrMalformed},
		{"alg が none", func() string {
			h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"k1"}`))
			p := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"me@example.com"}`))
			return h + "." + p + "."
		}, ErrMalformed},
	}

	v := newVerifier(key)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims, err := v.Verify(context.Background(), tt.token())
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if claims.Email == "" {
				t.Fatal("email が空")
			}
		})
	}
}

func TestRequire(t *testing.T) {
	key := newKey(t)
	v := newVerifier(key)
	h := v.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(EmailFrom(r.Context())))
	}))

	t.Run("ヘッダーなしは 403", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("code = %d", rec.Code)
		}
	})
	t.Run("本人以外は 403", func(t *testing.T) {
		c := validClaims()
		c["email"] = "someone@example.com"
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set(HeaderName, sign(t, key, "k1", c))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("code = %d", rec.Code)
		}
	})
	t.Run("本人は通り、メールが渡る", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set(HeaderName, sign(t, key, "k1", validClaims()))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != testEmail {
			t.Fatalf("code = %d, body = %q", rec.Code, rec.Body.String())
		}
	})
}

func TestDevBypass(t *testing.T) {
	h := DevBypass("dev@example.com", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(EmailFrom(r.Context())))
	}))
	for host, want := range map[string]int{
		"localhost:8787": http.StatusOK,
		"127.0.0.1:8787": http.StatusOK,
		"[::1]:8787":     http.StatusOK,
		"coffee.example": http.StatusForbidden,
		"localhost.evil": http.StatusForbidden,
		"x.workers.dev":  http.StatusForbidden,
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("host %s: code = %d, want %d", host, rec.Code, want)
		}
	}
}

func jwkJSON(kid string, pub *rsa.PublicKey) map[string]string {
	return map[string]string{
		"kid": kid,
		"kty": "RSA",
		"alg": "RS256",
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func TestRemoteKeys(t *testing.T) {
	k1, k2 := newKey(t), newKey(t)
	var calls atomic.Int32
	var serveK2 atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		keys := []map[string]string{jwkJSON("k1", &k1.PublicKey)}
		if serveK2.Load() {
			keys = append(keys, jwkJSON("k2", &k2.PublicKey))
		}
		json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))
	defer srv.Close()

	now := testNow
	rk := &RemoteKeys{URL: srv.URL, Client: srv.Client(), Now: func() time.Time { return now }}
	ctx := context.Background()

	got, err := rk.Key(ctx, "k1")
	if err != nil || got.N.Cmp(k1.PublicKey.N) != 0 {
		t.Fatalf("k1: %v", err)
	}
	if _, err := rk.Key(ctx, "k1"); err != nil || calls.Load() != 1 {
		t.Fatalf("キャッシュが効いていない: calls = %d", calls.Load())
	}

	// 鍵のローテーション直後: 短時間に未知の kid が来ても取り直さない
	serveK2.Store(true)
	if _, err := rk.Key(ctx, "k2"); !errors.Is(err, ErrUnknownKey) || calls.Load() != 1 {
		t.Fatalf("err = %v, calls = %d", err, calls.Load())
	}
	// 最短間隔を過ぎれば取り直して見つかる
	now = now.Add(2 * time.Minute)
	if _, err := rk.Key(ctx, "k2"); err != nil || calls.Load() != 2 {
		t.Fatalf("err = %v, calls = %d", err, calls.Load())
	}
	// TTL を過ぎれば既知の kid でも取り直す
	now = now.Add(2 * time.Hour)
	if _, err := rk.Key(ctx, "k1"); err != nil || calls.Load() != 3 {
		t.Fatalf("err = %v, calls = %d", err, calls.Load())
	}
}
