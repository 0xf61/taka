package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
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

func (s *Server) handleContexts(w http.ResponseWriter, r *http.Request) {
	list, active, err := docker.DiscoverContexts(s.defaultContext())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active":   active.Name,
		"contexts": list,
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
	s.setDefaultContext(body.Name)
	writeJSON(w, http.StatusOK, map[string]any{"active": body.Name})
}

func (s *Server) handleListContainers(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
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
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateContainer(w http.ResponseWriter, r *http.Request) {
	_, dc, err := s.dockerClient(r)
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
	if spec.Port == 0 && isPwnbox && dc.Transport == docker.TransportUnix {
		spec.Port = docker.FindFreePort(1337)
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

func (s *Server) handleInspectContainer(w http.ResponseWriter, r *http.Request) {
	client, _, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	detail, err := client.InspectContainer(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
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
	writeJSON(w, http.StatusOK, map[string]any{
		"images":  imgs,
		"presets": []string{"pwnbox", "kali", "arch", "alpine"},
	})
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
		"version":     version.Version,
		"commit":      version.Commit,
		"bind":        s.opts.Bind,
		"auth":        !s.opts.NoAuth,
		"context":     dc,
		"api_version": apiVer,
		"daemon_ok":   daemonOK,
		"wordlists":   s.opts.Config.Wordlists,
	})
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
