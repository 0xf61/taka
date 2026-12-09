package docker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// ImageUpdateStatus describes whether a local image has a newer version in its registry.
type ImageUpdateStatus string

const (
	StatusUpToDate        ImageUpdateStatus = "up_to_date"
	StatusUpdateAvailable ImageUpdateStatus = "update_available"
	StatusNotPulled       ImageUpdateStatus = "not_pulled"
	StatusLocalOnly       ImageUpdateStatus = "local_only"
	StatusCheckError      ImageUpdateStatus = "error"
)

// ImageUpdate is the result of checking a target image against its remote registry.
type ImageUpdate struct {
	Target       string            `json:"target"`
	Image        string            `json:"image"`
	Preset       string            `json:"preset,omitempty"`
	Status       ImageUpdateStatus `json:"status"`
	LocalDigest  string            `json:"local_digest,omitempty"`
	RemoteDigest string            `json:"remote_digest,omitempty"`
	Error        string            `json:"error,omitempty"`
}

const manifestAccept = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

var authParamRe = regexp.MustCompile(`(\w+)="([^"]*)"`)

// ParseImageRef splits an image reference into registry host, repository path, and tag.
func ParseImageRef(ref string) (registry, repo, tag string, err error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", "", "", fmt.Errorf("empty image reference")
	}
	if strings.Contains(ref, "@") {
		return "", "", "", fmt.Errorf("digest-pinned image cannot be checked for tag updates")
	}

	name := ref
	tag = "latest"
	lastSlash := strings.LastIndex(ref, "/")
	if colon := strings.LastIndex(ref, ":"); colon > lastSlash {
		name = ref[:colon]
		tag = ref[colon+1:]
	}
	if name == "" || tag == "" {
		return "", "", "", fmt.Errorf("invalid image reference %q", ref)
	}

	if slash := strings.Index(name, "/"); slash > 0 {
		first := name[:slash]
		if strings.ContainsAny(first, ".:") || first == "localhost" {
			registry = first
			repo = name[slash+1:]
		}
	}
	if registry == "" {
		registry = "registry-1.docker.io"
		if !strings.Contains(name, "/") {
			repo = "library/" + name
		} else {
			repo = name
		}
	} else if registry == "docker.io" || registry == "index.docker.io" {
		registry = "registry-1.docker.io"
		if !strings.Contains(repo, "/") {
			repo = "library/" + repo
		}
	}
	return registry, repo, tag, nil
}

func manifestScheme(registry string) string {
	host := registry
	if h, _, err := net.SplitHostPort(registry); err == nil {
		host = h
	}
	if host == "localhost" || host == "127.0.0.1" {
		return "http"
	}
	return "https"
}

// FetchRemoteDigests queries an OCI/Docker v2 registry for the manifest digest(s) of ref.
// It returns the top-level manifest/index digest and any platform manifest digests.
func FetchRemoteDigests(ctx context.Context, httpClient *http.Client, ref string) (string, []string, error) {
	registry, repo, tag, err := ParseImageRef(ref)
	if err != nil {
		return "", nil, err
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}

	manifestURL := fmt.Sprintf("%s://%s/v2/%s/manifests/%s", manifestScheme(registry), registry, repo, url.PathEscape(tag))

	resp, body, err := doManifestGet(ctx, httpClient, manifestURL, "")
	if err != nil {
		return "", nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		token, tokErr := fetchBearerToken(ctx, httpClient, resp.Header.Get("WWW-Authenticate"), repo)
		if tokErr != nil {
			return "", nil, tokErr
		}
		resp, body, err = doManifestGet(ctx, httpClient, manifestURL, token)
		if err != nil {
			return "", nil, err
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, fmt.Errorf("registry returned HTTP %d", resp.StatusCode)
	}

	primary := strings.TrimSpace(resp.Header.Get("Docker-Content-Digest"))
	if primary == "" {
		sum := sha256.Sum256(body)
		primary = "sha256:" + hex.EncodeToString(sum[:])
	}

	digests := []string{primary}
	var index struct {
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	if json.Unmarshal(body, &index) == nil {
		for _, m := range index.Manifests {
			if m.Digest != "" && m.Digest != primary {
				digests = append(digests, m.Digest)
			}
		}
	}
	return primary, digests, nil
}

func doManifestGet(ctx context.Context, httpClient *http.Client, manifestURL, token string) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept", manifestAccept)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return resp, nil, err
	}
	return resp, body, nil
}

func fetchBearerToken(ctx context.Context, httpClient *http.Client, header, repo string) (string, error) {
	params := map[string]string{}
	for _, m := range authParamRe.FindAllStringSubmatch(header, -1) {
		params[strings.ToLower(m[1])] = m[2]
	}
	realm := params["realm"]
	if realm == "" {
		return "", fmt.Errorf("registry auth required without bearer realm")
	}
	u, err := url.Parse(realm)
	if err != nil {
		return "", err
	}
	q := u.Query()
	if s := params["service"]; s != "" {
		q.Set("service", s)
	}
	scope := params["scope"]
	if scope == "" {
		scope = fmt.Sprintf("repository:%s:pull", repo)
	}
	q.Set("scope", scope)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("token endpoint returned HTTP %d", resp.StatusCode)
	}
	var tok struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tok); err != nil {
		return "", err
	}
	if tok.Token != "" {
		return tok.Token, nil
	}
	if tok.AccessToken != "" {
		return tok.AccessToken, nil
	}
	return "", fmt.Errorf("empty registry token")
}

// CheckImageUpdate compares a local image's RepoDigests against the remote registry.
func CheckImageUpdate(ctx context.Context, httpClient *http.Client, localImages []Image, target string) ImageUpdate {
	imgRef, preset, err := ResolveImage(target)
	if err != nil {
		return ImageUpdate{Target: target, Status: StatusCheckError, Error: err.Error()}
	}
	res := ImageUpdate{
		Target: target,
		Image:  imgRef,
		Preset: preset,
	}

	var matched *Image
	for i := range localImages {
		for _, t := range localImages[i].Tags {
			if t == imgRef {
				matched = &localImages[i]
				break
			}
		}
		if matched != nil {
			break
		}
	}
	if matched == nil {
		res.Status = StatusNotPulled
		return res
	}

	localDigests := extractDigests(matched.RepoDigests)
	if len(localDigests) == 0 {
		res.Status = StatusLocalOnly
		return res
	}
	res.LocalDigest = localDigests[0]

	primary, remoteDigests, err := FetchRemoteDigests(ctx, httpClient, imgRef)
	if err != nil {
		res.Status = StatusCheckError
		res.Error = err.Error()
		return res
	}
	res.RemoteDigest = primary

	for _, ld := range localDigests {
		for _, rd := range remoteDigests {
			if ld == rd {
				res.Status = StatusUpToDate
				return res
			}
		}
	}
	res.Status = StatusUpdateAvailable
	return res
}

func extractDigests(repoDigests []string) []string {
	out := make([]string, 0, len(repoDigests))
	for _, rd := range repoDigests {
		if _, d, ok := strings.Cut(rd, "@"); ok && d != "" {
			out = append(out, d)
		}
	}
	return out
}
