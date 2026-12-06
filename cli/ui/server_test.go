package ui

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xf61/taka/cli/auth"
	"github.com/0xf61/taka/cli/config"
)

func TestLoopbackGuard(t *testing.T) {
	if !IsLoopbackBind("127.0.0.1:7654") || !IsLoopbackBind("localhost:7654") {
		t.Fatal("expected loopback to be allowed")
	}
	if IsLoopbackBind("0.0.0.0:7654") {
		t.Fatal("expected 0.0.0.0 to be rejected")
	}
	_, err := NewServer(ServerOptions{Bind: "0.0.0.0:7654", NoAuth: true})
	if err == nil {
		t.Fatal("expected --no-auth on 0.0.0.0 to fail")
	}
}

func TestAuthAndCSRF(t *testing.T) {
	hash, err := auth.HashPassword("bridgepass")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(ServerOptions{
		Bind:   "127.0.0.1:7654",
		Config: config.Config{PasswordHash: hash, CookieSecret: "secret-1234567890"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Unauthenticated API call -> 401
	req := httptest.NewRequest(http.MethodGet, "/api/containers", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", rec.Code)
	}

	// Login without CSRF header -> 403
	req = httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewBufferString(`{"secret":"bridgepass"}`))
	rec = httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on login without CSRF header, got %d", rec.Code)
	}

	// Login with CSRF header -> cookie
	req = httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewBufferString(`{"secret":"bridgepass"}`))
	req.Header.Set("X-Taka-Requested-With", "1")
	rec = httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("login failed: %d", rec.Code)
	}
	cookie := rec.Result().Cookies()[0]

	// DNS rebinding Host header check
	h := srv.withSecurityMiddleware(srv.mux)
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Host = "rebind.evil.com:7654"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Host header, got %d", rec.Code)
	}

	// Mutation without CSRF header -> 403
	req = httptest.NewRequest(http.MethodPost, "/api/containers/abc/stop", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF header, got %d", rec.Code)
	}
}
