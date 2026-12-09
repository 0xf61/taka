package ui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xf61/taka/cli/auth"
	"github.com/0xf61/taka/cli/docker"
	"github.com/0xf61/taka/cli/version"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"version":       version.Version,
		"auth_required": !s.opts.NoAuth,
		"authenticated": s.isAuthorized(r),
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.Allow(r) {
		writeJSONError(w, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	var body struct {
		Secret string `json:"secret"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	ok := (s.opts.Config.PasswordHash != "" && auth.VerifyPassword(body.Secret, s.opts.Config.PasswordHash)) ||
		(s.opts.Config.TokenHash != "" && auth.VerifyToken(body.Secret, s.opts.Config.TokenHash))
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	ttl := time.Duration(s.opts.Config.CookieTTLSec) * time.Second
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	cookieVal, err := auth.IssueCookie(s.opts.Config.CookieSecret, ttl)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "cookie error")
		return
	}
	auth.SetSessionCookie(w, r, cookieVal, int(ttl.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	auth.ClearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type contextView struct {
	docker.Context
	Online     *bool  `json:"online,omitempty"`
	APIVersion string `json:"api_version,omitempty"`
	Error      string `json:"error,omitempty"`
}

func (s *Server) handleContexts(w http.ResponseWriter, r *http.Request) {
	list, active, err := docker.DiscoverContexts(s.defaultContext())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	views := make([]contextView, len(list))
	for i, c := range list {
		views[i] = contextView{Context: c}
	}
	if r.URL.Query().Get("probe") == "1" {
		pctx, cancel := context.WithTimeout(r.Context(), 1200*time.Millisecond)
		defer cancel()
		var wg sync.WaitGroup
		for i := range views {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				ver, perr := docker.NewClient(views[idx].Context).Ping(pctx)
				ok := perr == nil
				views[idx].Online = &ok
				if ok && ver != "" {
					views[idx].APIVersion = ver
				}
				if perr != nil {
					views[idx].Error = perr.Error()
				}
			}(i)
		}
		wg.Wait()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active":   active.Name,
		"contexts": views,
	})
}

func (s *Server) handleSetActiveContext(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := docker.UseContext(r.Context(), body.Name); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.defaultContext() != "" {
		s.setDefaultContext(body.Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": body.Name})
}

func (s *Server) handleListContainers(w http.ResponseWriter, r *http.Request) {
	client, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	all := r.URL.Query().Get("all") != "0"
	list, err := client.ListContainers(r.Context(), all)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":              err.Error(),
			"daemon_unreachable": true,
		})
		return
	}
	for i := range list {
		populateContainerURLs(r, dc, &list[i])
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateContainer(w http.ResponseWriter, r *http.Request) {
	client, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var spec docker.RunSpec
	if err := decodeJSON(r, &spec); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	spec.Detach = true
	isPwnbox := spec.Preset == "pwnbox" || (spec.Preset == "" && spec.Image == "") || strings.HasSuffix(spec.Image, ":pwnbox")
	if spec.Port == 0 && isPwnbox {
		if dc.Transport == docker.TransportUnix {
			spec.Port = docker.FindFreePort(1337)
		} else {
			spec.Port = findRemoteFreePort(r.Context(), client, 1337)
		}
	}
	if spec.BindHost == "" && (!s.loopback || dc.Transport != docker.TransportUnix) {
		spec.BindHost = "0.0.0.0"
	}
	if len(spec.Wordlists) == 0 && len(s.opts.Config.Wordlists) > 0 {
		spec.Wordlists = s.opts.Config.Wordlists
	}
	id, err := docker.RunContainer(r.Context(), dc, spec)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "port": spec.Port})
}

func findRemoteFreePort(ctx context.Context, client docker.Client, start int) int {
	used := map[int]bool{}
	if list, err := client.ListContainers(ctx, true); err == nil {
		for _, c := range list {
			for _, p := range c.Ports {
				if p.PublicPort > 0 {
					used[p.PublicPort] = true
				}
			}
		}
	}
	for p := start; p < start+100; p++ {
		if !used[p] {
			return p
		}
	}
	return start
}

func (s *Server) handleInspectContainer(w http.ResponseWriter, r *http.Request) {
	client, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	detail, err := client.InspectContainer(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	populateContainerURLs(r, dc, &detail.Container)
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleContainerStats(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	stats, err := client.ContainerStats(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleContainerLogs(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	lines, err := client.ContainerLogs(r.Context(), r.PathValue("id"), tail)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
}

func (s *Server) handleContainerDiff(w http.ResponseWriter, r *http.Request) {
	_, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	allDiff := r.URL.Query().Get("all") == "1"
	includeCache := r.URL.Query().Get("include_cache") == "1"
	paths, err := docker.SummarizeContainerDiff(r.Context(), dc, r.PathValue("id"), allDiff, includeCache)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paths": paths})
}

type lazyExportWriter struct {
	w        http.ResponseWriter
	filename string
	started  bool
}

func (l *lazyExportWriter) Write(p []byte) (int, error) {
	if !l.started {
		l.started = true
		l.w.Header().Set("Content-Type", "application/gzip")
		l.w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, l.filename))
	}
	return l.w.Write(p)
}

func (s *Server) handleExportContainer(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	client, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	id := r.PathValue("id")
	if err := docker.ValidateName(id); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	targetPath := strings.TrimSpace(r.URL.Query().Get("path"))
	allDiff := r.URL.Query().Get("all") == "1"
	includeCache := r.URL.Query().Get("include_cache") == "1"

	filename := docker.ExportFilename(r.Context(), client, id, time.Now())
	lw := &lazyExportWriter{w: w, filename: filename}
	opts := docker.ExportOptions{
		TargetPath:   targetPath,
		AllDiff:      allDiff,
		IncludeCache: includeCache,
	}
	if err := docker.ExportContainerArchive(r.Context(), dc, id, opts, lw); err != nil {
		if !lw.started {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = fmt.Fprintf(w, "\nexport error: %v\n", err)
	}
}

func (s *Server) handleImportContainer(w http.ResponseWriter, r *http.Request) {
	_, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	id := r.PathValue("id")
	dest := strings.TrimSpace(r.URL.Query().Get("dest"))
	defer r.Body.Close()
	if err := docker.ImportContainerArchive(r.Context(), dc, id, dest, io.LimitReader(r.Body, 512<<20)); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleStartContainer(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := client.StartContainer(r.Context(), r.PathValue("id")); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleStopContainer(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := client.StopContainer(r.Context(), r.PathValue("id")); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteContainer(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	force := r.URL.Query().Get("force") == "1"
	if err := client.RemoveContainer(r.Context(), r.PathValue("id"), force); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListNetworks(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	nets, err := client.ListNetworks(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, nets)
}

func (s *Server) handleCreateNetwork(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		Name     string `json:"name"`
		Driver   string `json:"driver"`
		Subnet   string `json:"subnet"`
		Internal bool   `json:"internal"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	n, err := client.CreateNetwork(r.Context(), body.Name, body.Driver, body.Subnet, body.Internal)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *Server) handleConnectNetwork(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		Container string `json:"container"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := client.ConnectNetwork(r.Context(), r.PathValue("id"), body.Container); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDisconnectNetwork(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		Container string `json:"container"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := client.DisconnectNetwork(r.Context(), r.PathValue("id"), body.Container); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteNetwork(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := client.RemoveNetwork(r.Context(), r.PathValue("id")); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListImages(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	imgs, err := client.ListImages(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	sortImagesForTaka(imgs)
	writeJSON(w, http.StatusOK, map[string]any{
		"images":  imgs,
		"presets": []string{"pwnbox", "kali", "arch", "alpine"},
	})
}

func (s *Server) handleCheckImages(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Targets []string `json:"targets"`
	}
	if r.Body != nil {
		_ = decodeJSON(r, &req)
	}
	targets := req.Targets
	if len(targets) == 0 {
		targets = []string{"pwnbox", "kali", "arch", "alpine"}
	}
	imgs, err := client.ListImages(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	httpClient := &http.Client{Timeout: 8 * time.Second}
	results := make([]docker.ImageUpdate, len(targets))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Add(1)
		go func(idx int, tgt string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = docker.CheckImageUpdate(r.Context(), httpClient, imgs, tgt)
		}(i, target)
	}
	wg.Wait()

	writeJSON(w, http.StatusOK, map[string]any{
		"results": results,
	})
}

func (s *Server) handleListPulls(w http.ResponseWriter, r *http.Request) {
	_, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs": s.pulls.list(dc.Name),
	})
}

func (s *Server) handlePullImage(w http.ResponseWriter, r *http.Request) {
	_, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Target string `json:"target"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Target) == "" {
		writeJSONError(w, http.StatusBadRequest, "target is required")
		return
	}

	_, ch, unsub, err := s.pulls.startOrAttach(dc, strings.TrimSpace(req.Target))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)

	for {
		select {
		case <-r.Context().Done():
			// Client disconnected (e.g. page refresh); background pull keeps running.
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, _ := json.Marshal(ev)
			_, _ = w.Write(append(b, '\n'))
			if flusher != nil {
				flusher.Flush()
			}
			if ev.OK || ev.Error != "" {
				return
			}
		}
	}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	evCh, errCh := client.Events(r.Context())
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, ok := <-evCh:
			if !ok {
				return
			}
			raw, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
			flusher.Flush()
		case <-errCh:
			return
		}
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	client, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	apiVer := ""
	daemonOK := false
	if v, perr := client.Ping(r.Context()); perr == nil {
		apiVer = v
		daemonOK = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":       version.Version,
		"commit":        version.Commit,
		"bind":          s.opts.Bind,
		"auth":          !s.opts.NoAuth,
		"context":       dc,
		"api_version":   apiVer,
		"daemon_ok":     daemonOK,
		"wordlists":     s.opts.Config.Wordlists,
		"host_env_keys": hostEnvKeys(),
	})
}

func hostEnvKeys() []string {
	var keys []string
	for _, kv := range os.Environ() {
		if k, _, ok := strings.Cut(kv, "="); ok && k != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

var sshHostCache sync.Map // map[string]string

func populateContainerURLs(r *http.Request, dc docker.Context, c *docker.Container) {
	for i := range c.Ports {
		if c.Ports[i].PublicPort > 0 {
			c.Ports[i].URL = resolvePortURL(r, dc, c.Ports[i])
			if c.Ports[i].PrivatePort == 1337 {
				c.TuxeeURL = c.Ports[i].URL
			}
		}
	}
}

func resolveTuxeeURL(r *http.Request, dc docker.Context, ports []docker.PortBinding) string {
	for _, p := range ports {
		if p.PrivatePort == 1337 && p.PublicPort > 0 {
			return resolvePortURL(r, dc, p)
		}
	}
	return ""
}

func resolvePortURL(r *http.Request, dc docker.Context, p docker.PortBinding) string {
	if p.PublicPort <= 0 {
		return ""
	}
	hostIP := strings.Trim(strings.TrimSpace(p.HostIP), "[]")
	host := ""
	switch hostIP {
	case "", "0.0.0.0", "::", "127.0.0.1", "::1":
		switch {
		case strings.HasPrefix(dc.Host, "ssh://"):
			if u, err := url.Parse(dc.Host); err == nil && u.Hostname() != "" {
				host = resolveSSHHostname(r.Context(), u.Hostname())
			}
		case strings.HasPrefix(dc.Host, "tcp://"), strings.HasPrefix(dc.Host, "http://"), strings.HasPrefix(dc.Host, "https://"):
			if u, err := url.Parse(dc.Host); err == nil && u.Hostname() != "" {
				host = u.Hostname()
			}
		default:
			host = requestHostname(r)
		}
	default:
		host = hostIP
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(p.PublicPort))
}

func requestHostname(r *http.Request) string {
	if r == nil || r.Host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(r.Host, "[]")
}

func resolveSSHHostname(ctx context.Context, target string) string {
	if cached, ok := sshHostCache.Load(target); ok {
		return cached.(string)
	}
	resolved := target
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(tctx, "ssh", "-G", "--", target).Output()
	if err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(out)))
		for sc.Scan() {
			line := sc.Text()
			if rest, ok := strings.CutPrefix(line, "hostname "); ok {
				if h := strings.TrimSpace(rest); h != "" {
					resolved = h
				}
				break
			}
		}
	}
	sshHostCache.Store(target, resolved)
	return resolved
}

func imageSortRank(img docker.Image) int {
	best := 2
	for _, tag := range img.Tags {
		low := strings.ToLower(tag)
		if strings.HasPrefix(low, "taka-") {
			return 0
		}
		if strings.HasPrefix(low, docker.RegistryPrefix) || strings.HasPrefix(low, "taka:") {
			if best > 1 {
				best = 1
			}
		}
	}
	return best
}

func sortImagesForTaka(imgs []docker.Image) {
	sort.SliceStable(imgs, func(i, j int) bool {
		return imageSortRank(imgs[i]) < imageSortRank(imgs[j])
	})
}
