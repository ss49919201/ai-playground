package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// RFC 7636 Appendix B のテストベクタ
const (
	rfcVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	rfcChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

func TestS256CodeChallenge_RFC7636Vector(t *testing.T) {
	if got := S256CodeChallenge(rfcVerifier); got != rfcChallenge {
		t.Fatalf("S256CodeChallenge() = %q, want %q", got, rfcChallenge)
	}
}

func TestNormalizePKCEParams(t *testing.T) {
	tests := []struct {
		name       string
		challenge  string
		method     string
		wantMethod string
		wantErr    error
	}{
		{"PKCEなし", "", "", "", nil},
		{"S256", rfcChallenge, "S256", "S256", nil},
		{"plain", rfcVerifier, "plain", "plain", nil},
		{"メソッド省略時はplain", rfcVerifier, "", "plain", nil},
		{"チャレンジなしでメソッドのみ", "", "S256", "", ErrPKCEMethodWithoutChallenge},
		{"未知のメソッド", rfcChallenge, "S512", "", ErrInvalidCodeChallengeMethod},
		{"小文字のs256は不可", rfcChallenge, "s256", "", ErrInvalidCodeChallengeMethod},
		{"短すぎる (42文字)", strings.Repeat("a", 42), "plain", "", ErrInvalidCodeChallenge},
		{"最短 (43文字)", strings.Repeat("a", 43), "plain", "plain", nil},
		{"最長 (128文字)", strings.Repeat("a", 128), "plain", "plain", nil},
		{"長すぎる (129文字)", strings.Repeat("a", 129), "plain", "", ErrInvalidCodeChallenge},
		{"不正な文字", strings.Repeat("a", 42) + "+", "plain", "", ErrInvalidCodeChallenge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizePKCEParams(tt.challenge, tt.method)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.wantMethod {
				t.Fatalf("method = %q, want %q", got, tt.wantMethod)
			}
		})
	}
}

func newTestCode(t *testing.T, challenge, method string) AuthorizationCode {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, err := NewAuthorizationCode("code", "client", "user", "https://example.com/cb", nil, now, now.Add(time.Minute), challenge, method)
	if err != nil {
		t.Fatalf("NewAuthorizationCode() error = %v", err)
	}
	return c
}

func TestNewAuthorizationCode_PKCE(t *testing.T) {
	c := newTestCode(t, rfcVerifier, "")
	if c.CodeChallengeMethod != CodeChallengeMethodPlain {
		t.Errorf("default method = %q, want plain", c.CodeChallengeMethod)
	}
	if !c.UsesPKCE() {
		t.Error("UsesPKCE() = false, want true")
	}

	now := time.Now()
	if _, err := NewAuthorizationCode("code", "client", "user", "https://example.com/cb", nil, now, now.Add(time.Minute), rfcChallenge, "bogus"); err == nil {
		t.Error("invalid method: want error, got nil")
	}
}

func TestVerifyPKCE(t *testing.T) {
	s256 := newTestCode(t, rfcChallenge, "S256")
	plain := newTestCode(t, rfcVerifier, "plain")
	none := newTestCode(t, "", "")

	tests := []struct {
		name     string
		code     AuthorizationCode
		verifier string
		want     bool
	}{
		{"S256 一致", s256, rfcVerifier, true},
		{"S256 不一致", s256, strings.Repeat("x", 43), false},
		{"S256 でチャレンジ自体を送っても不可", s256, rfcChallenge, false},
		{"S256 ベリファイアなし", s256, "", false},
		{"plain 一致", plain, rfcVerifier, true},
		{"plain 不一致", plain, strings.Repeat("x", 43), false},
		{"形式不正のベリファイア", plain, "short", false},
		{"PKCEなし・ベリファイアなし", none, "", true},
		{"PKCEなしでベリファイアを送るのは不可", none, rfcVerifier, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.code.VerifyPKCE(tt.verifier); got != tt.want {
				t.Fatalf("VerifyPKCE() = %v, want %v", got, tt.want)
			}
		})
	}
}
