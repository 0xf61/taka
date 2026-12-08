package ui

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xf61/taka/cli/auth"
	"github.com/0xf61/taka/cli/config"
	"github.com/0xf61/taka/cli/docker"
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

func TestResolveTuxeeURL(t *testing.T) {
	ports := []docker.PortBinding{{PrivatePort: 1337, PublicPort: 1338, HostIP: "127.0.0.1"}}
	req := httptest.NewRequest(http.MethodGet, "/api/containers", nil)
	req.Host = "192.168.1.20:1331"

	// Unix context accessed from LAN -> uses request hostname
	if got := resolveTuxeeURL(req, docker.Context{Transport: docker.TransportUnix}, ports); got != "http://192.168.1.20:1338" {
		t.Fatalf("unix LAN tuxee URL = %q, want http://192.168.1.20:1338", got)
	}

	// TCP context -> uses TCP endpoint host
	if got := resolveTuxeeURL(req, docker.Context{Transport: docker.TransportCLI, Host: "tcp://10.10.138.8:2375"}, ports); got != "http://10.10.138.8:1338" {
		t.Fatalf("tcp tuxee URL = %q, want http://10.10.138.8:1338", got)
	}

	// Explicit non-loopback HostIP -> preserved
	explicit := []docker.PortBinding{{PrivatePort: 1337, PublicPort: 1337, HostIP: "10.0.0.42"}}
	if got := resolveTuxeeURL(req, docker.Context{Transport: docker.TransportCLI, Host: "ssh://docker"}, explicit); got != "http://10.0.0.42:1337" {
		t.Fatalf("explicit HostIP tuxee URL = %q, want http://10.0.0.42:1337", got)
	}
}

func TestSortImagesForTaka(t *testing.T) {
	imgs := []docker.Image{
		{ID: "1", Tags: []string{"alpine:latest"}},
		{ID: "2", Tags: []string{"ghcr.io/0xf61/taka:pwnbox"}},
		{ID: "3", Tags: []string{"taka-custom:dev"}},
		{ID: "4", Tags: []string{"ubuntu:24.04"}},
		{ID: "5", Tags: []string{"taka-kali:latest"}},
	}
	sortImagesForTaka(imgs)
	want := []string{"3", "5", "2", "1", "4"}
	for i, w := range want {
		if imgs[i].ID != w {
			t.Fatalf("pos %d = %q, want %q (full order: %+v)", i, imgs[i].ID, w, imgs)
		}
	}
}
