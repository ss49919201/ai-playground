package access

import (
	"context"
	"log"
	"net"
	"net/http"
	"strings"
)

// HeaderName は Cloudflare Access が JWT を載せるリクエストヘッダー。
const HeaderName = "Cf-Access-Jwt-Assertion"

type ctxKey struct{}

// EmailFrom はミドルウェアが確認したログイン中のメールアドレスを返す。
func EmailFrom(ctx context.Context) string {
	s, _ := ctx.Value(ctxKey{}).(string)
	return s
}

// WithEmail はログイン中のメールアドレスを context に入れる。
func WithEmail(ctx context.Context, email string) context.Context {
	return context.WithValue(ctx, ctxKey{}, email)
}

// Require は JWT を検証できたリクエストだけを next に渡す。
// それ以外は 403 を返す（ログイン画面へのリダイレクトは Cloudflare Access が担う）。
func (v *Verifier) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get(HeaderName)
		if token == "" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		claims, err := v.Verify(r.Context(), token)
		if err != nil {
			log.Printf("access: 認証失敗: %v", err)
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithEmail(r.Context(), claims.Email)))
	})
}

// DevBypass は開発用に検証を省き、固定のメールアドレスでログインした扱いにする。
// 誤って本番で有効にしても外から使えないよう、localhost 宛てのリクエストだけを通す。
func DevBypass(email string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithEmail(r.Context(), email)))
	})
}

func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
