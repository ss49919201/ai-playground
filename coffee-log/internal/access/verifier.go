// Package access は Cloudflare Access が付与する JWT を検証し、
// 本人のメールアドレス以外からのリクエストを拒否する。
//
// Cloudflare Access の前段でブロックされるのが基本だが、Access を経由しない
// 経路（workers.dev の URL など）から直接アクセスされた場合に備えて、
// アプリ側でも JWT の署名・aud・有効期限・メールアドレスを確認する。
package access

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Claims は検証済み JWT から取り出した値。
type Claims struct {
	Email string
}

// KeySource は kid から公開鍵を返す。
type KeySource interface {
	Key(ctx context.Context, kid string) (*rsa.PublicKey, error)
}

// Verifier は Cloudflare Access の JWT を検証する。
type Verifier struct {
	Keys         KeySource
	Issuer       string // 例: https://myteam.cloudflareaccess.com
	Audience     string // Access アプリケーションの AUD タグ
	AllowedEmail string // 利用を許可する唯一のメールアドレス
	Now          func() time.Time
}

var (
	ErrMalformed     = errors.New("access: JWT の形式が不正")
	ErrSignature     = errors.New("access: 署名が不正")
	ErrExpired       = errors.New("access: 有効期限切れ")
	ErrClaims        = errors.New("access: iss または aud が一致しない")
	ErrEmailNotAllow = errors.New("access: 許可されていないメールアドレス")
)

type header struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type payload struct {
	Iss   string          `json:"iss"`
	Aud   json.RawMessage `json:"aud"` // 文字列または文字列の配列
	Exp   int64           `json:"exp"`
	Nbf   int64           `json:"nbf"`
	Email string          `json:"email"`
}

// Verify は JWT を検証し、許可されたユーザーであれば Claims を返す。
func (v *Verifier) Verify(ctx context.Context, token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrMalformed
	}

	var h header
	if err := decodeSegment(parts[0], &h); err != nil {
		return nil, ErrMalformed
	}
	if h.Alg != "RS256" {
		return nil, fmt.Errorf("%w: 未対応の alg %q", ErrMalformed, h.Alg)
	}

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrMalformed
	}
	key, err := v.Keys.Key(ctx, h.Kid)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return nil, ErrSignature
	}

	var p payload
	if err := decodeSegment(parts[1], &p); err != nil {
		return nil, ErrMalformed
	}

	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	t := now().Unix()
	if p.Exp == 0 || t >= p.Exp {
		return nil, ErrExpired
	}
	if p.Nbf != 0 && t < p.Nbf {
		return nil, ErrExpired
	}
	if p.Iss != v.Issuer || !containsAud(p.Aud, v.Audience) {
		return nil, ErrClaims
	}
	if !strings.EqualFold(p.Email, v.AllowedEmail) {
		return nil, ErrEmailNotAllow
	}
	return &Claims{Email: p.Email}, nil
}

func decodeSegment(seg string, dst any) error {
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func containsAud(raw json.RawMessage, want string) bool {
	if want == "" {
		return false
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return one == want
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		for _, a := range many {
			if a == want {
				return true
			}
		}
	}
	return false
}
