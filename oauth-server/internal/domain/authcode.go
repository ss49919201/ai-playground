package domain

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"time"
)

// PKCE (RFC 7636) で使用するコードチャレンジメソッド。
const (
	CodeChallengeMethodPlain = "plain"
	CodeChallengeMethodS256  = "S256"
)

// PKCE のエラー
var (
	ErrInvalidCodeChallengeMethod = errors.New("無効なPKCEコードチャレンジメソッドです")
	ErrInvalidCodeChallenge       = errors.New("無効なPKCEコードチャレンジです")
	ErrPKCEMethodWithoutChallenge = errors.New("code_challenge なしで code_challenge_method が指定されています")
)

// AuthorizationCode は認可コードフローで使用される一時的なコードを表す値オブジェクトです。
// 一度使用されると無効になります。イミュータブルとして扱います。
type AuthorizationCode struct {
	Value       string    // 認可コード自体の値 (ランダム文字列)
	ClientID    ClientID  // このコードを発行されたクライアントのID
	UserID      UserID    // このコードに関連付けられたユーザーのID
	RedirectURI string    // 認可リクエストで使用されたリダイレクトURI
	Scopes      []Scope   // 認可リクエストで許可されたスコープ
	ExpiresAt   time.Time // 認可コードの有効期限 (通常は短い、例: 10分)
	IssuedAt    time.Time // 認可コードの発行日時
	// --- PKCE (Proof Key for Code Exchange, RFC 7636) 関連フィールド (オプション) ---
	CodeChallenge       string // PKCE コードチャレンジ (空の場合は PKCE 未使用)
	CodeChallengeMethod string // PKCE チャレンジメソッド ("S256" または "plain")
}

// NewAuthorizationCode は新しい AuthorizationCode 値オブジェクトを生成するファクトリ関数です。
// value は認可コード文字列、clientID, userID, redirectURI, scopes は関連情報、
// issuedAt, expiresAt は発行日時と有効期限です。
// この関数は純粋関数として振る舞います。
func NewAuthorizationCode(value string, clientID ClientID, userID UserID, redirectURI string, scopes []Scope, issuedAt, expiresAt time.Time, codeChallenge, codeChallengeMethod string) (AuthorizationCode, error) {
	// --- バリデーション ---
	if value == "" {
		return AuthorizationCode{}, errors.New("認可コードの値は必須です")
	}
	if clientID == "" {
		return AuthorizationCode{}, errors.New("クライアントIDは必須です")
	}
	if userID == "" {
		// 認可コードは必ずユーザーに紐づくはず
		return AuthorizationCode{}, errors.New("ユーザーIDは必須です")
	}
	if redirectURI == "" {
		// リダイレクトURIも必須 (トークンリクエスト時の検証に使用)
		return AuthorizationCode{}, errors.New("リダイレクトURIは必須です")
	}
	if expiresAt.Before(issuedAt) {
		return AuthorizationCode{}, errors.New("認可コードの有効期限が発行日時より前です")
	}
	// PKCE関連のバリデーション (オプション)
	codeChallengeMethod, err := NormalizePKCEParams(codeChallenge, codeChallengeMethod)
	if err != nil {
		return AuthorizationCode{}, err
	}

	// --- 値オブジェクト生成 ---
	scopesCopy := make([]Scope, len(scopes))
	copy(scopesCopy, scopes)

	return AuthorizationCode{
		Value:               value,
		ClientID:            clientID,
		UserID:              userID,
		RedirectURI:         redirectURI,
		Scopes:              scopesCopy,
		ExpiresAt:           expiresAt,
		IssuedAt:            issuedAt,
		CodeChallenge:       codeChallenge,
		CodeChallengeMethod: codeChallengeMethod,
	}, nil
}

// IsExpired は指定された時刻 (now) において認可コードが有効期限切れかどうかを返します。
// このメソッドは純粋関数です。
func (c AuthorizationCode) IsExpired(now time.Time) bool {
	if c.ExpiresAt.IsZero() {
		return false // 通常は有効期限必須
	}
	return !now.Before(c.ExpiresAt)
}

// UsesPKCE は認可コードが PKCE 付きで発行されたかどうかを返します。
func (c AuthorizationCode) UsesPKCE() bool {
	return c.CodeChallenge != ""
}

// VerifyPKCE は提供されたコードベリファイアが、保存されたコードチャレンジと一致するか検証します (RFC 7636 Section 4.6)。
// PKCE なしで発行されたコードに code_verifier が送られた場合も不一致として扱います
// (ダウングレード攻撃対策, RFC 9700 Section 2.1.1)。
// このメソッドは純粋関数です。
func (c AuthorizationCode) VerifyPKCE(codeVerifier string) bool {
	if !c.UsesPKCE() {
		return codeVerifier == ""
	}
	if !isValidPKCEValue(codeVerifier) {
		return false
	}

	var computed string
	switch c.CodeChallengeMethod {
	case CodeChallengeMethodPlain:
		computed = codeVerifier
	case CodeChallengeMethodS256:
		computed = S256CodeChallenge(codeVerifier)
	default:
		return false
	}
	return subtle.ConstantTimeCompare([]byte(computed), []byte(c.CodeChallenge)) == 1
}

// S256CodeChallenge は code_verifier から S256 方式のコードチャレンジ
// (BASE64URL-ENCODE(SHA256(ASCII(code_verifier)))) を計算します。
func S256CodeChallenge(codeVerifier string) string {
	h := sha256.Sum256([]byte(codeVerifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// NormalizePKCEParams は認可リクエストの PKCE パラメータを検証し、正規化したメソッドを返します。
// - code_challenge が空なら PKCE 未使用 (メソッドも空である必要がある)
// - code_challenge_method が省略された場合は "plain" (RFC 7636 Section 4.3)
// - code_challenge は 43〜128 文字の unreserved 文字である必要がある
func NormalizePKCEParams(codeChallenge, codeChallengeMethod string) (string, error) {
	if codeChallenge == "" {
		if codeChallengeMethod != "" {
			return "", ErrPKCEMethodWithoutChallenge
		}
		return "", nil
	}
	if codeChallengeMethod == "" {
		codeChallengeMethod = CodeChallengeMethodPlain
	}
	if codeChallengeMethod != CodeChallengeMethodPlain && codeChallengeMethod != CodeChallengeMethodS256 {
		return "", ErrInvalidCodeChallengeMethod
	}
	if !isValidPKCEValue(codeChallenge) {
		return "", ErrInvalidCodeChallenge
	}
	return codeChallengeMethod, nil
}

// isValidPKCEValue は値が RFC 7636 の code_verifier / code_challenge の形式
// (43〜128 文字の [A-Z] / [a-z] / [0-9] / "-" / "." / "_" / "~") を満たすか判定します。
func isValidPKCEValue(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '-', c == '.', c == '_', c == '~':
		default:
			return false
		}
	}
	return true
}
