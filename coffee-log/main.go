//go:build !(js && wasm)

// Workers を使わずにローカルで動かすためのエントリーポイント（go run .）。
// D1 などの Cloudflare の機能は使えないため、画面の確認用。
package main

import (
	"log"
	"net/http"
	"os"

	"github.com/ss49919201/ai-playground/coffee-log/internal/app"
)

func main() {
	h, err := app.New(app.LoadConfig(os.Getenv), http.DefaultClient)
	if err != nil {
		log.Fatal(err)
	}
	addr := "localhost:8787"
	log.Printf("listening on http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, h))
}
