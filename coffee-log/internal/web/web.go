// Package web は画面（サーバー側で組み立てる HTML）を返すハンドラーをまとめる。
package web

import (
	"embed"
	"html/template"
	"log"
	"net/http"

	"github.com/ss49919201/ai-playground/coffee-log/internal/access"
)

//go:embed templates/*.html
var templateFS embed.FS

var templates = template.Must(template.ParseFS(templateFS, "templates/*.html"))

// Routes は画面のルーティングを返す。
func Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", home)
	return mux
}

func home(w http.ResponseWriter, r *http.Request) {
	render(w, "home.html", map[string]any{
		"Email": access.EmailFrom(r.Context()),
	})
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := templates.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("web: テンプレートの描画に失敗: %v", err)
	}
}
