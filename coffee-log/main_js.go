//go:build js && wasm

package main

import (
	"net/http"
	"sync"

	"github.com/syumai/workers-go"
	"github.com/syumai/workers-go/cloudflare"
	"github.com/syumai/workers-go/cloudflare/fetch"

	"github.com/ss49919201/ai-playground/coffee-log/internal/app"
)

func main() {
	// 環境変数はリクエストの処理中にしか読めないため、最初のリクエストで Handler を組み立てる。
	var (
		once    sync.Once
		handler http.Handler
		initErr error
	)
	workers.Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() {
			cfg := app.LoadConfig(cloudflare.Getenv)
			client := fetch.NewClient().HTTPClient(fetch.RedirectModeFollow)
			handler, initErr = app.New(cfg, client)
		})
		if initErr != nil {
			http.Error(w, initErr.Error(), http.StatusInternalServerError)
			return
		}
		handler.ServeHTTP(w, r)
	}))
}
