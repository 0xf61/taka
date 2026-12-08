package docker

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestGunzipIfNeeded(t *testing.T) {
	plain := []byte("plain tar bytes")
	r, closeFn, err := gunzipIfNeeded(bytes.NewReader(plain))
	if err != nil {
		t.Fatalf("plain: unexpected error: %v", err)
	}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("plain read: %v", err)
	}
	if err := closeFn(); err != nil {
		t.Fatalf("plain close: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("plain got %q, want %q", got, plain)
	}

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	r, closeFn, err = gunzipIfNeeded(&gzBuf)
	if err != nil {
		t.Fatalf("gzip: unexpected error: %v", err)
	}
	got, err = io.ReadAll(r)
	if err != nil {
		t.Fatalf("gzip read: %v", err)
	}
	if err := closeFn(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("gzip got %q, want %q", got, plain)
	}

	// Corrupt gzip header
	if _, _, err := gunzipIfNeeded(bytes.NewReader([]byte{0x1f, 0x8b, 0x00, 0x00})); err == nil {
		t.Fatal("expected error for corrupt gzip stream")
	}
}

func TestParseNetworksJSON(t *testing.T) {
	raw := []byte(`[
		{
			"Id": "abcdef1234567890",
			"Name": "bloodhound_default",
			"Driver": "bridge",
			"Scope": "local",
			"Internal": false,
			"IPAM": {"Config": [{"Subnet": "172.18.0.0/16"}]},
			"Containers": {
				"1111111111112222": {"Name": "bh-api", "IPv4Address": "172.18.0.2/16"},
				"3333333333334444": {"Name": "bh-db", "IPv4Address": "172.18.0.3/16"}
			}
		},
		{
			"Id": "9999999999990000",
			"Name": "airgap",
			"Driver": "bridge",
			"Scope": "local",
			"Internal": true,
			"IPAM": {"Config": [{"Subnet": "10.77.0.0/24"}]},
			"Containers": {}
		}
	]`)
	nets, err := parseNetworksJSON(raw)
	if err != nil {
		t.Fatalf("parseNetworksJSON: %v", err)
	}
	if len(nets) != 2 {
		t.Fatalf("got %d networks, want 2", len(nets))
	}
	if nets[0].Name != "airgap" || !nets[0].Internal || nets[0].Subnet != "10.77.0.0/24" || len(nets[0].Containers) != 0 {
		t.Fatalf("unexpected first network: %+v", nets[0])
	}
	if nets[1].Name != "bloodhound_default" || nets[1].Internal || nets[1].Subnet != "172.18.0.0/16" || len(nets[1].Containers) != 2 {
		t.Fatalf("unexpected second network: %+v", nets[1])
	}
}

func TestParseDiffOutputCacheExclusion(t *testing.T) {
	raw := []byte(`C /home
C /home/pwnbox
A /home/pwnbox/.cache
A /home/pwnbox/.cache/fish
A /home/pwnbox/.cache/fish/generated_completions/gh.fish
A /home/pwnbox/.taka-casts
A /home/pwnbox/.taka-casts/taka-20261208-1.cast
C /root
A /root/.cache/pip/http-v2
A /root/.nxc/nxc.conf
A /etc/hosts
`)

	entries, err := parseDiffOutput(raw, false, false)
	if err != nil {
		t.Fatalf("parseDiffOutput default: %v", err)
	}
	for _, e := range entries {
		if isCachePath(e.path) {
			t.Fatalf("unexpected cache path in default diff: %s", e.path)
		}
		if e.path == "/etc/hosts" {
			t.Fatalf("unexpected /etc/hosts in default diff")
		}
	}
	var gotCast, gotNxc bool
	for _, e := range entries {
		if e.path == "/home/pwnbox/.taka-casts/taka-20261208-1.cast" {
			gotCast = true
		}
		if e.path == "/root/.nxc/nxc.conf" {
			gotNxc = true
		}
	}
	if !gotCast || !gotNxc {
		t.Fatalf("expected cast=%v and nxc=%v in default diff", gotCast, gotNxc)
	}

	withCache, err := parseDiffOutput(raw, false, true)
	if err != nil {
		t.Fatalf("parseDiffOutput includeCache: %v", err)
	}
	var gotFishCache bool
	for _, e := range withCache {
		if e.path == "/home/pwnbox/.cache/fish/generated_completions/gh.fish" {
			gotFishCache = true
		}
	}
	if !gotFishCache {
		t.Fatalf("expected fish cache when includeCache=true")
	}
}

type mockInspectClient struct {
	Client
	detail ContainerDetail
	err    error
}

func (m mockInspectClient) InspectContainer(_ context.Context, _ string) (ContainerDetail, error) {
	return m.detail, m.err
}

func TestExportFilename(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 9, 33, 0, time.UTC)

	got := ExportFilename(context.Background(), mockInspectClient{
		detail: ContainerDetail{Container: Container{Name: "/taka-tfs"}},
	}, "f623033c655890833db93922100b663d6b4da5c7990801d7ae2d7834e1d93ada", now)
	if got != "taka-tfs-20261208-120933.tar.gz" {
		t.Fatalf("got %q, want %q", got, "taka-tfs-20261208-120933.tar.gz")
	}

	fallback := ExportFilename(context.Background(), mockInspectClient{
		err: errors.New("boom"),
	}, "f623033c655890833db93922100b663d6b4da5c7990801d7ae2d7834e1d93ada", now)
	if fallback != "f623033c6558-20261208-120933.tar.gz" {
		t.Fatalf("fallback got %q, want %q", fallback, "f623033c6558-20261208-120933.tar.gz")
	}
}

func TestParseDiffOutputCacheOnlyPrunesParentDirs(t *testing.T) {
	raw := []byte(`C /home
C /home/pwnbox
A /home/pwnbox/.cache
A /home/pwnbox/.cache/fish/generated_completions/gh.fish
D /home/pwnbox/old.txt
`)
	entries, err := parseDiffOutput(raw, false, false)
	if err != nil {
		t.Fatalf("parseDiffOutput: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 entries for cache/delete-only diff, got %+v", entries)
	}
}

func TestTerminalExecArgsUnixContext(t *testing.T) {
	dc := Context{Name: "orbstack", Transport: TransportUnix}
	args := TerminalExecArgs(dc, "mybox", TerminalOpts{Record: true})
	joined := strings.Join(args, " ")
	if !strings.HasPrefix(joined, "--context orbstack exec -it") {
		t.Fatalf("expected --context orbstack prefix, got: %s", joined)
	}
}
