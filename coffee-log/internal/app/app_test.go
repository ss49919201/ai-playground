package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewRequiresConfig(t *testing.T) {
	_, err := New(Config{AccessTeamDomain: "x.cloudflareaccess.com"}, http.DefaultClient)
	if !errors.Is(err, ErrConfig) {
		t.Fatalf("err = %v", err)
	}
}

func TestNewBlocksWithoutToken(t *testing.T) {
	h, err := New(Config{
		AccessTeamDomain: "x.cloudflareaccess.com",
		AccessAudience:   "aud",
		AllowedEmail:     "me@example.com",
	}, http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("code = %d", rec.Code)
	}
}

func TestDevHome(t *testing.T) {
	h, err := New(Config{DevEmail: "dev@example.com"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://localhost:8787/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "dev@example.com") {
		t.Fatalf("code = %d, body = %s", rec.Code, rec.Body.String())
	}
}
