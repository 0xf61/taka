package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/0xf61/taka/cli/version"
)

const releaseURL = "https://api.github.com/repos/0xf61/taka/releases/latest"

type releaseInfo struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// Check queries GitHub Releases for a newer DateVer release.
func Check(ctx context.Context) (latestTag string, newer bool, err error) {
	rel, err := fetchRelease(ctx)
	if err != nil {
		return "", false, err
	}
	return rel.TagName, version.IsNewer(version.Version, rel.TagName), nil
}

// Apply downloads the matching OS/Arch binary and SHA256SUMS.txt, verifies, and atomically replaces the executable.
func Apply(ctx context.Context) (string, error) {
	rel, err := fetchRelease(ctx)
	if err != nil {
		return "", err
	}
	if !version.IsNewer(version.Version, rel.TagName) {
		return rel.TagName, nil
	}
	assetName := fmt.Sprintf("taka-%s-%s", runtime.GOOS, runtime.GOARCH)
	binURL, sumURL := findAssetURLs(rel, assetName)
	if binURL == "" || sumURL == "" {
		return "", fmt.Errorf("release %s missing %s or SHA256SUMS.txt", rel.TagName, assetName)
	}
	sums, err := downloadBytes(ctx, sumURL, 1<<20)
	if err != nil {
		return "", err
	}
	expected := parseChecksum(string(sums), assetName)
	if expected == "" {
		return "", fmt.Errorf("checksum for %s not found", assetName)
	}
	if err := replaceExecutable(ctx, binURL, expected); err != nil {
		return "", err
	}
	return rel.TagName, nil
}

func fetchRelease(ctx context.Context) (releaseInfo, error) {
	data, err := downloadBytes(ctx, releaseURL, 2<<20)
	if err != nil {
		return releaseInfo{}, err
	}
	var rel releaseInfo
	if err := json.Unmarshal(data, &rel); err != nil {
		return releaseInfo{}, err
	}
	return rel, nil
}

func findAssetURLs(rel releaseInfo, assetName string) (string, string) {
	var binURL, sumURL string
	for _, a := range rel.Assets {
		if !strings.HasPrefix(a.BrowserDownloadURL, "https://") {
			continue
		}
		if a.Name == assetName {
			binURL = a.BrowserDownloadURL
		} else if a.Name == "SHA256SUMS.txt" {
			sumURL = a.BrowserDownloadURL
		}
	}
	return binURL, sumURL
}

func parseChecksum(sums, target string) string {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == target {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

func downloadBytes(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	if !strings.HasPrefix(rawURL, "https://") {
		return nil, errors.New("refusing non-HTTPS URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "taka-updater")
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" {
				return errors.New("refusing redirect to non-HTTPS URL")
			}
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && rawURL == releaseURL {
		return nil, errors.New("no published GitHub release found yet")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d fetching %s", resp.StatusCode, rawURL)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response exceeds %d bytes", limit)
	}
	return data, nil
}

func replaceExecutable(ctx context.Context, binURL, expectedHex string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o755)
	if st, err := os.Stat(exe); err == nil {
		mode = st.Mode().Perm()
	}
	data, err := downloadBytes(ctx, binURL, 64<<20)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != expectedHex {
		return errors.New("SHA256 checksum mismatch")
	}
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".taka-update-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, exe)
}
