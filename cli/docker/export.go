package docker

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"sort"
	"strings"
	"time"
)

var defaultExportPrefixes = []string{"/root/", "/home/", "/workspace/"}
var noisyDiffPrefixes = []string{"/tmp/", "/run/", "/proc/", "/sys/", "/dev/", "/var/cache/", "/var/log/"}

// ExportOptions configures container archive export.
type ExportOptions struct {
	TargetPath   string
	AllDiff      bool
	IncludeCache bool
}

// ExportFilename resolves a human-friendly <container_name>-<YYYYMMDD-HHMMSS>.tar.gz
// filename using InspectContainer, falling back to shortID(id) on error.
func ExportFilename(ctx context.Context, client Client, id string, now time.Time) string {
	name := ""
	if client != nil {
		if detail, err := client.InspectContainer(ctx, id); err == nil {
			name = detail.Name
		}
	}
	safe := sanitizeFilename(name)
	if safe == "" {
		safe = sanitizeFilename(shortID(id))
	}
	if safe == "" {
		safe = "taka-export"
	}
	return fmt.Sprintf("%s-%s.tar.gz", safe, now.UTC().Format("20060102-150405"))
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(strings.TrimPrefix(name, "/"))
	if name == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	s := strings.TrimLeft(b.String(), ".-")
	if len(s) > 128 {
		s = s[:128]
	}
	return s
}

// ExportContainerArchive streams a gzipped tar archive of either a specific
// container path or the container's overlayfs diff under /root, /home, /workspace.
func ExportContainerArchive(ctx context.Context, dc Context, id string, opts ExportOptions, w io.Writer) error {
	if err := ValidateName(id); err != nil {
		return err
	}
	if opts.TargetPath != "" {
		if err := validateContainerPath(opts.TargetPath); err != nil {
			return err
		}
		return copyPathAsTarGz(ctx, dc, id, opts.TargetPath, w)
	}

	diffPaths, err := containerDiffPaths(ctx, dc, id, opts.AllDiff, opts.IncludeCache)
	if err != nil {
		return err
	}
	if len(diffPaths) == 0 {
		return errors.New("no changed files found in container diff")
	}

	running, err := isContainerRunning(ctx, dc, id)
	if err != nil {
		return err
	}
	if !running {
		return exportStoppedDiff(ctx, dc, id, diffPaths, w)
	}

	var input bytes.Buffer
	for _, p := range diffPaths {
		input.WriteString(strings.TrimPrefix(p, "/"))
		input.WriteByte('\n')
	}

	args := []string{"exec", "-i", id, "sh", "-c",
		`while IFS= read -r p; do [ -L "/$p" ] || { [ -e "/$p" ] && [ ! -d "/$p" ]; } && printf '%s\n' "$p"; done | tar -C / -czf - -T -`,
	}
	cmd := dockerCmd(ctx, dc, args...)
	cmd.Stdin = &input
	cmd.Stdout = w
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("docker export diff: %s", msg)
	}
	return nil
}

// ImportContainerArchive extracts a .tar or .tar.gz stream into destPath inside the container.
func ImportContainerArchive(ctx context.Context, dc Context, id, destPath string, r io.Reader) error {
	if err := ValidateName(id); err != nil {
		return err
	}
	if destPath == "" {
		destPath = "/"
	}
	if err := validateContainerPath(destPath); err != nil {
		return err
	}
	stdin, closeStream, err := gunzipIfNeeded(r)
	if err != nil {
		return fmt.Errorf("docker import: %w", err)
	}
	defer closeStream()
	args := append(contextPrefixArgs(dc), "cp", "-", id+":"+destPath)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("docker import: %s", msg)
	}
	if err := closeStream(); err != nil {
		return fmt.Errorf("docker import: %w", err)
	}
	return nil
}

func gunzipIfNeeded(r io.Reader) (io.Reader, func() error, error) {
	br := bufio.NewReader(r)
	hdr, err := br.Peek(2)
	if err != nil && err != io.EOF {
		return nil, nil, err
	}
	if len(hdr) == 2 && hdr[0] == 0x1f && hdr[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid gzip stream: %w", err)
		}
		return gz, gz.Close, nil
	}
	return br, func() error { return nil }, nil
}

func validateContainerPath(p string) error {
	if !strings.HasPrefix(p, "/") || strings.Contains(p, "..") || strings.ContainsAny(p, "\x00\n\r:") {
		return errors.New("invalid container path")
	}
	return nil
}

func copyPathAsTarGz(ctx context.Context, dc Context, id, path string, w io.Writer) error {
	cmd := dockerCmd(ctx, dc, "cp", id+":"+path, "-")
	gz := gzip.NewWriter(w)
	cmd.Stdout = gz
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = gz.Close()
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("docker cp: %s", msg)
	}
	return gz.Close()
}

func exportStoppedDiff(ctx context.Context, dc Context, id string, diffPaths []string, w io.Writer) error {
	wanted := make(map[string]bool, len(diffPaths))
	rootSet := make(map[string]bool)
	for _, p := range diffPaths {
		wanted[p] = true
		if root := topLevelRoot(p); root != "" {
			rootSet[root] = true
		}
	}
	roots := make([]string, 0, len(rootSet))
	for r := range rootSet {
		roots = append(roots, r)
	}
	sort.Strings(roots)

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, root := range roots {
		if err := copyFilteredRootToTar(ctx, dc, id, root, wanted, tw); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}

func topLevelRoot(p string) string {
	trimmed := strings.TrimPrefix(p, "/")
	if trimmed == "" {
		return ""
	}
	if idx := strings.IndexByte(trimmed, '/'); idx >= 0 {
		return "/" + trimmed[:idx]
	}
	return "/" + trimmed
}

func copyFilteredRootToTar(ctx context.Context, dc Context, id, root string, wanted map[string]bool, tw *tar.Writer) error {
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := dockerCmd(cctx, dc, "cp", id+":"+root, "-")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	tr := tar.NewReader(stdout)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			cancel()
			_ = stdout.Close()
			_ = cmd.Wait()
			return fmt.Errorf("docker cp %s: %w", root, err)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		clean := path.Clean("/" + strings.TrimPrefix(hdr.Name, "./"))
		if !wanted[clean] {
			continue
		}
		outHdr := *hdr
		outHdr.Name = strings.TrimPrefix(clean, "/")
		if len(outHdr.PAXRecords) > 0 {
			pax := make(map[string]string, len(outHdr.PAXRecords))
			for k, v := range outHdr.PAXRecords {
				if k != "path" {
					pax[k] = v
				}
			}
			outHdr.PAXRecords = pax
		}
		if err := tw.WriteHeader(&outHdr); err != nil {
			cancel()
			_ = stdout.Close()
			_ = cmd.Wait()
			return err
		}
		if hdr.Size > 0 {
			if _, err := io.Copy(tw, tr); err != nil {
				cancel()
				_ = stdout.Close()
				_ = cmd.Wait()
				return err
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("docker cp %s: %s", root, msg)
	}
	return nil
}

func isContainerRunning(ctx context.Context, dc Context, id string) (bool, error) {
	out, err := dockerCmd(ctx, dc, "inspect", "-f", "{{.State.Running}}", id).Output()
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

func containerDiffPaths(ctx context.Context, dc Context, id string, allDiff, includeCache bool) ([]string, error) {
	entries, err := containerDiffEntries(ctx, dc, id, allDiff, includeCache)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.path
	}
	return paths, nil
}

type diffEntry struct {
	kind byte
	path string
}

func isCachePath(p string) bool {
	return strings.Contains(p, "/.cache/") || strings.HasSuffix(p, "/.cache")
}

func containerDiffEntries(ctx context.Context, dc Context, id string, allDiff, includeCache bool) ([]diffEntry, error) {
	out, err := dockerCmd(ctx, dc, "diff", id).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("docker diff: %s", strings.TrimSpace(string(out)))
	}
	return parseDiffOutput(out, allDiff, includeCache)
}

func parseDiffOutput(out []byte, allDiff, includeCache bool) ([]diffEntry, error) {
	var raw []diffEntry
	filteredParents := make(map[string]bool)
	markAncestors := func(p string) {
		for idx := len(p) - 1; idx > 0; idx-- {
			if p[idx] == '/' {
				filteredParents[p[:idx]] = true
			}
		}
	}

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if len(line) < 3 {
			continue
		}
		kind := line[0]
		p := strings.TrimSpace(line[2:])
		if p == "" || strings.ContainsAny(p, "\x00\n\r") {
			continue
		}
		if kind != 'A' && kind != 'C' {
			markAncestors(p)
			continue
		}
		if !includeCache && isCachePath(p) {
			markAncestors(p)
			continue
		}
		if allDiff {
			if hasAnyPrefix(p+"/", noisyDiffPrefixes) {
				markAncestors(p)
				continue
			}
			raw = append(raw, diffEntry{kind: kind, path: p})
			continue
		}
		if hasAnyPrefix(p+"/", defaultExportPrefixes) {
			raw = append(raw, diffEntry{kind: kind, path: p})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	// Prune C parent directories that only existed because of filtered-out children (e.g. .cache or D).
	for {
		hasKeptChild := make(map[string]bool, len(raw))
		for _, e := range raw {
			for idx := len(e.path) - 1; idx > 0; idx-- {
				if e.path[idx] == '/' {
					hasKeptChild[e.path[:idx]] = true
				}
			}
		}
		kept := make([]diffEntry, 0, len(raw))
		removed := false
		for _, e := range raw {
			if e.kind == 'C' && filteredParents[e.path] && !hasKeptChild[e.path] {
				removed = true
				continue
			}
			kept = append(kept, e)
		}
		raw = kept
		if !removed {
			break
		}
	}
	return raw, nil
}

// SummarizeContainerDiff returns a human-readable list of changed/added paths
// to be exported: newly added directories collapse to "dir/*", while partially
// modified base directories (C) are omitted in favor of their changed children.
func SummarizeContainerDiff(ctx context.Context, dc Context, id string, allDiff, includeCache bool) ([]string, error) {
	if err := ValidateName(id); err != nil {
		return nil, err
	}
	entries, err := containerDiffEntries(ctx, dc, id, allDiff, includeCache)
	if err != nil {
		return nil, err
	}
	hasChild := make(map[string]bool, len(entries))
	for _, e := range entries {
		for idx := len(e.path) - 1; idx > 0; idx-- {
			if e.path[idx] == '/' {
				hasChild[e.path[:idx]] = true
			}
		}
	}
	addedDirPrefixes := make([]string, 0)
	for _, e := range entries {
		if e.kind == 'A' && hasChild[e.path] {
			addedDirPrefixes = append(addedDirPrefixes, e.path+"/")
		}
	}
	sort.Slice(addedDirPrefixes, func(i, j int) bool {
		return len(addedDirPrefixes[i]) < len(addedDirPrefixes[j])
	})

	seen := map[string]bool{}
	out := make([]string, 0)
	for _, e := range entries {
		if hasAnyPrefix(e.path, addedDirPrefixes) {
			continue
		}
		if e.kind == 'A' && hasChild[e.path] {
			label := e.path + "/*"
			if !seen[label] {
				seen[label] = true
				out = append(out, label)
			}
			continue
		}
		if hasChild[e.path] {
			// Partially modified base directory (e.g. /root, /home/pwnbox): omit dir itself.
			continue
		}
		if !seen[e.path] {
			seen[e.path] = true
			out = append(out, e.path)
		}
	}
	sort.Strings(out)
	return out, nil
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, pre := range prefixes {
		if strings.HasPrefix(s, pre) {
			return true
		}
	}
	return false
}
