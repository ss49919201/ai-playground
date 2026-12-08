package app

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/ss49919201/ai-playground/go/oauth-server/internal/adapters/storage"
	"github.com/ss49919201/ai-playground/go/oauth-server/internal/domain"
	"golang.org/x/crypto/bcrypt"
)

const (
	testVerifier    = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	testChallenge   = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	testRedirectURI = "https://client.example.com/cb"
	testSecret      = "s3cret"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

type pkceEnv struct {
	auth  *AuthService
	token *TokenService
}

func newPKCEEnv(t *testing.T, requirePKCE bool) pkceEnv {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := fixedClock{now}
	hasher := storage.NewBcryptHasher(bcrypt.MinCost)

	clientRepo := storage.NewInMemoryClientRepository()
	userRepo := storage.NewInMemoryUserRepository()
	codeRepo := storage.NewInMemoryAuthorizationCodeRepository()
	tokenRepo := storage.NewInMemoryTokenRepository()

	hashed, err := hasher.Hash(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	grants := []domain.GrantType{domain.GrantTypeAuthorizationCode}
	for _, c := range []struct {
		id     domain.ClientID
		secret domain.ClientSecret
	}{{"public", ""}, {"confidential", domain.ClientSecret(hashed)}} {
		client, err := domain.NewClient(c.id, c.secret, string(c.id), []string{testRedirectURI}, grants, []domain.Scope{"read"}, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := clientRepo.Save(ctx, client); err != nil {
			t.Fatal(err)
		}
	}

	return pkceEnv{
		auth: NewAuthService(clientRepo, userRepo, codeRepo, tokenRepo, hasher,
			storage.RandomCodeIssuer{}, storage.RandomTokenIssuer{}, clock,
			AuthServiceConfig{AuthCodeLifetime: time.Minute, AccessTokenLifetime: time.Hour, RequirePKCE: requirePKCE}),
		token: NewTokenService(clientRepo, userRepo, codeRepo, tokenRepo, hasher,
			storage.RandomTokenIssuer{}, clock,
			TokenServiceConfig{AccessTokenLifetime: time.Hour, RefreshTokenLifetime: 24 * time.Hour}),
	}
}

// authorize は認可リクエストを送り、リダイレクト先のクエリを返します。
func (e pkceEnv) authorize(t *testing.T, clientID domain.ClientID, challenge, method string) url.Values {
	t.Helper()
	resp, err := e.auth.Authorize(context.Background(), AuthorizeRequest{
		ResponseType:        "code",
		ClientID:            clientID,
		RedirectURI:         testRedirectURI,
		Scope:               "read",
		State:               "xyz",
		UserID:              "user-1",
		CodeChallenge:       challenge,
		CodeChallengeMethod: method,
	})
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	u, err := url.Parse(resp.RedirectURI)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

func (e pkceEnv) exchange(clientID domain.ClientID, secret, code, verifier string) (IssueTokenResponse, error) {
	return e.token.IssueToken(context.Background(), IssueTokenRequest{
		GrantType:    string(domain.GrantTypeAuthorizationCode),
		Code:         code,
		RedirectURI:  testRedirectURI,
		ClientID:     clientID,
		ClientSecret: secret,
		CodeVerifier: verifier,
	})
}

func wantOAuthError(t *testing.T, err error, code string) {
	t.Helper()
	var oe *OAuthError
	if !errors.As(err, &oe) || oe.Code != code {
		t.Fatalf("err = %v, want OAuthError %q", err, code)
	}
}

func TestPKCE_PublicClientS256RoundTrip(t *testing.T) {
	env := newPKCEEnv(t, false)
	q := env.authorize(t, "public", testChallenge, "S256")
	if q.Get("error") != "" {
		t.Fatalf("unexpected error redirect: %v", q)
	}
	if q.Get("state") != "xyz" {
		t.Errorf("state = %q, want xyz", q.Get("state"))
	}

	resp, err := env.exchange("public", "", q.Get("code"), testVerifier)
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
	if resp.AccessToken == "" {
		t.Error("access token is empty")
	}
}

func TestPKCE_PlainRoundTrip(t *testing.T) {
	env := newPKCEEnv(t, false)
	q := env.authorize(t, "public", testVerifier, "") // メソッド省略時は plain
	if _, err := env.exchange("public", "", q.Get("code"), testVerifier); err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
}

func TestPKCE_PublicClientRequiresChallenge(t *testing.T) {
	env := newPKCEEnv(t, false)
	q := env.authorize(t, "public", "", "")
	if q.Get("error") != "invalid_request" {
		t.Fatalf("error = %q, want invalid_request", q.Get("error"))
	}
	if q.Get("code") != "" {
		t.Error("code must not be issued")
	}
}

func TestPKCE_InvalidChallengeParams(t *testing.T) {
	env := newPKCEEnv(t, false)
	for name, p := range map[string][2]string{
		"unknown method": {testChallenge, "S512"},
		"too short":      {"abc", "S256"},
		"method only":    {"", "S256"},
	} {
		t.Run(name, func(t *testing.T) {
			q := env.authorize(t, "confidential", p[0], p[1])
			if q.Get("error") != "invalid_request" {
				t.Fatalf("error = %q, want invalid_request", q.Get("error"))
			}
		})
	}
}

func TestPKCE_ConfidentialClientOptionalByDefault(t *testing.T) {
	env := newPKCEEnv(t, false)
	q := env.authorize(t, "confidential", "", "")
	if q.Get("error") != "" {
		t.Fatalf("unexpected error redirect: %v", q)
	}
	if _, err := env.exchange("confidential", testSecret, q.Get("code"), ""); err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
}

func TestPKCE_RequirePKCEAppliesToConfidentialClients(t *testing.T) {
	env := newPKCEEnv(t, true)
	q := env.authorize(t, "confidential", "", "")
	if q.Get("error") != "invalid_request" {
		t.Fatalf("error = %q, want invalid_request", q.Get("error"))
	}

	q = env.authorize(t, "confidential", testChallenge, "S256")
	if _, err := env.exchange("confidential", testSecret, q.Get("code"), testVerifier); err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
}

func TestPKCE_TokenRequestRejections(t *testing.T) {
	tests := []struct {
		name      string
		challenge string
		verifier  string
	}{
		{"wrong verifier", testChallenge, "wrong-verifier-wrong-verifier-wrong-verifier"},
		{"missing verifier", testChallenge, ""},
		{"verifier for a code issued without PKCE", "", testVerifier},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newPKCEEnv(t, false)
			method := ""
			if tt.challenge != "" {
				method = "S256"
			}
			q := env.authorize(t, "confidential", tt.challenge, method)
			_, err := env.exchange("confidential", testSecret, q.Get("code"), tt.verifier)
			wantOAuthError(t, err, "invalid_grant")
		})
	}
}
