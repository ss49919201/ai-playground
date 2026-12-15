// Package app はアプリ全体の http.Handler を組み立てる。
package app

import (
	"errors"
	"net/http"
	"strings"

	"github.com/ss49919201/ai-playground/coffee-log/internal/access"
	"github.com/ss49919201/ai-playground/coffee-log/internal/web"
)

// Config は環境変数から読み込む設定。
type Config struct {
	// ACCESS_TEAM_DOMAIN: Cloudflare Access のチームドメイン（例: myteam.cloudflareaccess.com）
	AccessTeamDomain string
	// ACCESS_AUD: Access アプリケーションの AUD タグ
	AccessAudience string
	// ALLOWED_EMAIL: 利用を許可する本人のメールアドレス
	AllowedEmail string
	// DEV_EMAIL: 開発時のみ。設定すると Access の検証を省き、localhost からのアクセスをこのメールで扱う
	DevEmail string
}

// LoadConfig は getenv から設定を読み込む。
func LoadConfig(getenv func(string) string) Config {
	return Config{
		AccessTeamDomain: strings.TrimSpace(getenv("ACCESS_TEAM_DOMAIN")),
		AccessAudience:   strings.TrimSpace(getenv("ACCESS_AUD")),
		AllowedEmail:     strings.TrimSpace(getenv("ALLOWED_EMAIL")),
		DevEmail:         strings.TrimSpace(getenv("DEV_EMAIL")),
	}
}

// ErrConfig は認証に必要な設定が足りないときに返る。
var ErrConfig = errors.New("ACCESS_TEAM_DOMAIN, ACCESS_AUD, ALLOWED_EMAIL を設定してください")

// New はアプリの Handler を返す。client は Access の公開鍵の取得に使う。
func New(cfg Config, client *http.Client) (http.Handler, error) {
	routes := web.Routes()

	if cfg.DevEmail != "" {
		return access.DevBypass(cfg.DevEmail, routes), nil
	}
	if cfg.AccessTeamDomain == "" || cfg.AccessAudience == "" || cfg.AllowedEmail == "" {
		return nil, ErrConfig
	}

	team := strings.TrimSuffix(strings.TrimPrefix(cfg.AccessTeamDomain, "https://"), "/")
	issuer := "https://" + team
	v := &access.Verifier{
		Keys:         &access.RemoteKeys{URL: issuer + "/cdn-cgi/access/certs", Client: client},
		Issuer:       issuer,
		Audience:     cfg.AccessAudience,
		AllowedEmail: cfg.AllowedEmail,
	}
	return v.Require(routes), nil
}
