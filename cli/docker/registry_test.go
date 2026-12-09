package docker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseImageRef(t *testing.T) {
	cases := []struct {
		ref      string
		registry string
		repo     string
		tag      string
		wantErr  bool
	}{
		{"ghcr.io/0xf61/taka:pwnbox", "ghcr.io", "0xf61/taka", "pwnbox", false},
		{"debian:12-slim", "registry-1.docker.io", "library/debian", "12-slim", false},
		{"alpine/socat:latest", "registry-1.docker.io", "alpine/socat", "latest", false},
		{"docker:cli", "registry-1.docker.io", "library/docker", "cli", false},
		{"localhost:5000/my/app", "localhost:5000", "my/app", "latest", false},
		{"ghcr.io/0xf61/taka@sha256:abc", "", "", "", true},
	}
	for _, tc := range cases {
		reg, repo, tag, err := ParseImageRef(tc.ref)
		if (err != nil) != tc.wantErr {
			t.Errorf("ParseImageRef(%q) err=%v wantErr=%v", tc.ref, err, tc.wantErr)
			continue
		}
		if err == nil && (reg != tc.registry || repo != tc.repo || tag != tc.tag) {
			t.Errorf("ParseImageRef(%q) = (%q, %q, %q), want (%q, %q, %q)", tc.ref, reg, repo, tag, tc.registry, tc.repo, tc.tag)
		}
	}
}

func TestFetchRemoteDigestsAndCheckUpdate(t *testing.T) {
	const indexDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	const amd64Digest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	const oldDigest = "sha256:9999999999999999999999999999999999999999999999999999999999999999"

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"tok123"}`))
			return
		}
		if r.URL.Path == "/v2/0xf61/taka/manifests/pwnbox" {
			if r.Header.Get("Authorization") != "Bearer tok123" {
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="test",scope="repository:0xf61/taka:pull"`, srv.URL))
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Docker-Content-Digest", indexDigest)
			w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
			_, _ = fmt.Fprintf(w, `{"manifests":[{"digest":%q}]}`, amd64Digest)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	host := strings.TrimPrefix(srv.URL, "http://")
	ref := host + "/0xf61/taka:pwnbox"

	// 1. Not pulled
	res := CheckImageUpdate(context.Background(), srv.Client(), nil, ref)
	if res.Status != StatusNotPulled {
		t.Fatalf("expected not_pulled, got %s", res.Status)
	}

	// 2. Local only (no RepoDigests)
	res = CheckImageUpdate(context.Background(), srv.Client(), []Image{{Tags: []string{ref}}}, ref)
	if res.Status != StatusLocalOnly {
		t.Fatalf("expected local_only, got %s", res.Status)
	}

	// 3. Up to date (matches platform manifest digest)
	res = CheckImageUpdate(context.Background(), srv.Client(), []Image{{
		Tags:        []string{ref},
		RepoDigests: []string{host + "/0xf61/taka@" + amd64Digest},
	}}, ref)
	if res.Status != StatusUpToDate {
		t.Fatalf("expected up_to_date, got %s (err=%s)", res.Status, res.Error)
	}

	// 4. Update available
	res = CheckImageUpdate(context.Background(), srv.Client(), []Image{{
		Tags:        []string{ref},
		RepoDigests: []string{host + "/0xf61/taka@" + oldDigest},
	}}, ref)
	if res.Status != StatusUpdateAvailable {
		t.Fatalf("expected update_available, got %s", res.Status)
	}
}

func TestManifestScheme(t *testing.T) {
	cases := []struct {
		registry string
		want     string
	}{
		{"localhost", "http"},
		{"localhost:5000", "http"},
		{"127.0.0.1", "http"},
		{"127.0.0.1:5000", "http"},
		{"localhost.evil.com", "https"},
		{"127.0.0.1.nip.io:5000", "https"},
		{"ghcr.io", "https"},
	}
	for _, tc := range cases {
		if got := manifestScheme(tc.registry); got != tc.want {
			t.Errorf("manifestScheme(%q) = %q, want %q", tc.registry, got, tc.want)
		}
	}
}
