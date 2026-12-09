package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/0xf61/taka/cli/auth"
	"github.com/0xf61/taka/cli/config"
	"github.com/0xf61/taka/cli/docker"
)

// ServerOptions configures the embedded taka WebUI server.
type ServerOptions struct {
	Bind            string
	NoAuth          bool
	DefaultContext  string
	Config          config.Config
	GeneratedSecret string
}

// Server serves the embedded WebUI and Docker control API.
type Server struct {
	opts     ServerOptions
	loopback bool
	mu       sync.RWMutex
	limiter  *auth.RateLimiter
	tunnels  *tunnelManager
	pulls    *pullManager
	mux      *http.ServeMux
}

// IsLoopbackBind reports whether addr resolves exclusively to a loopback interface.
func IsLoopbackBind(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// NewServer constructs a configured Server or returns an error if security invariants fail.
func NewServer(opts ServerOptions) (*Server, error) {
	if opts.Bind == "" {
		opts.Bind = config.DefaultBind
	}
	loopback := IsLoopbackBind(opts.Bind)
	if opts.NoAuth && !loopback {
		return nil, errors.New("--no-auth is only permitted when bound to 127.0.0.1 or localhost")
	}
	if !opts.NoAuth {
		if opts.Config.PasswordHash == "" && opts.Config.TokenHash == "" {
			return nil, errors.New("no password or token configured; run `taka auth set` first")
		}
		if len(opts.Config.CookieSecret) < 16 {
			return nil, errors.New("invalid cookie secret")
		}
	}
	s := &Server{
		opts:     opts,
		loopback: loopback,
		limiter:  auth.NewRateLimiter(10, time.Minute),
		tunnels:  newTunnelManager(),
		pulls:    newPullManager(),
		mux:      http.NewServeMux(),
	}
	s.registerRoutes()
	return s, nil
}

func (s *Server) registerRoutes() {
	sub, _ := fs.Sub(assetsFS, "assets")

	s.mux.HandleFunc("GET /{$}", s.serveAsset(sub, "index.html", "text/html; charset=utf-8"))
	s.mux.HandleFunc("GET /assets/app.css", s.serveAsset(sub, "app.css", "text/css; charset=utf-8"))
	s.mux.HandleFunc("GET /assets/app.js", s.serveAsset(sub, "app.js", "application/javascript; charset=utf-8"))
	s.mux.HandleFunc("GET /assets/vendor/xterm.css", s.serveAsset(sub, "vendor/xterm.css", "text/css; charset=utf-8"))
	s.mux.HandleFunc("GET /assets/vendor/xterm.min.js", s.serveAsset(sub, "vendor/xterm.min.js", "application/javascript; charset=utf-8"))
	s.mux.HandleFunc("GET /assets/vendor/addon-fit.min.js", s.serveAsset(sub, "vendor/addon-fit.min.js", "application/javascript; charset=utf-8"))

	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("POST /api/login", s.guardCSRF(s.handleLogin))
	s.mux.HandleFunc("POST /api/logout", s.guardCSRF(s.handleLogout))

	s.mux.HandleFunc("GET /api/contexts", s.guard(s.handleContexts))
	s.mux.HandleFunc("POST /api/contexts/active", s.guardMutate(30*time.Second, s.handleSetActiveContext))

	s.mux.HandleFunc("GET /api/containers", s.guard(s.handleListContainers))
	s.mux.HandleFunc("POST /api/containers", s.guardMutate(5*time.Minute, s.handleCreateContainer))
	s.mux.HandleFunc("GET /api/containers/{id}", s.guard(s.handleInspectContainer))
	s.mux.HandleFunc("GET /api/containers/{id}/stats", s.guard(s.handleContainerStats))
	s.mux.HandleFunc("GET /api/containers/{id}/logs", s.guard(s.handleContainerLogs))
	s.mux.HandleFunc("GET /api/containers/{id}/diff", s.guard(s.handleContainerDiff))
	s.mux.HandleFunc("GET /api/containers/{id}/term", s.guardSSE(s.handleContainerTerm))
	s.mux.HandleFunc("GET /api/containers/{id}/export", s.guard(s.handleExportContainer))
	s.mux.HandleFunc("POST /api/containers/{id}/import", s.guardMutate(10*time.Minute, s.handleImportContainer))
	s.mux.HandleFunc("POST /api/containers/{id}/start", s.guardMutate(30*time.Second, s.handleStartContainer))
	s.mux.HandleFunc("POST /api/containers/{id}/stop", s.guardMutate(30*time.Second, s.handleStopContainer))
	s.mux.HandleFunc("DELETE /api/containers/{id}", s.guardMutate(30*time.Second, s.handleDeleteContainer))

	s.mux.HandleFunc("GET /api/networks", s.guard(s.handleListNetworks))
	s.mux.HandleFunc("POST /api/networks", s.guardMutate(30*time.Second, s.handleCreateNetwork))
	s.mux.HandleFunc("POST /api/networks/{id}/connect", s.guardMutate(30*time.Second, s.handleConnectNetwork))
	s.mux.HandleFunc("POST /api/networks/{id}/disconnect", s.guardMutate(30*time.Second, s.handleDisconnectNetwork))
	s.mux.HandleFunc("DELETE /api/networks/{id}", s.guardMutate(30*time.Second, s.handleDeleteNetwork))

	s.mux.HandleFunc("GET /api/images", s.guard(s.handleListImages))
	s.mux.HandleFunc("POST /api/images/check", s.guardMutate(30*time.Second, s.handleCheckImages))
	s.mux.HandleFunc("GET /api/images/pull", s.guard(s.handleListPulls))
	s.mux.HandleFunc("POST /api/images/pull", s.guardMutate(30*time.Minute, s.handlePullImage))
	s.mux.HandleFunc("GET /api/tunnels", s.guard(s.handleListTunnels))
	s.mux.HandleFunc("POST /api/tunnels", s.guardMutate(30*time.Second, s.handleCreateTunnel))
	s.mux.HandleFunc("DELETE /api/tunnels/{id}", s.guardMutate(15*time.Second, s.handleDeleteTunnel))
	s.mux.HandleFunc("GET /api/events", s.guardSSE(s.handleEvents))
	s.mux.HandleFunc("GET /api/settings", s.guard(s.handleSettings))
}

func (s *Server) serveAsset(sub fs.FS, name, ctype string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(sub, name)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", ctype)
		_, _ = w.Write(data)
	}
}

// ListenAndServe starts the HTTP server until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	defer s.tunnels.closeAll()
	ln, err := net.Listen("tcp", s.opts.Bind)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           s.withSecurityMiddleware(s.mux),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		WriteTimeout:      0, // required for long-lived SSE /api/events
	}
	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	fmt.Printf("taka bridge ready at http://%s\n", ln.Addr().String())
	if !s.loopback {
		fmt.Println("warning: listening on non-loopback address without TLS; use SSH tunnel, NetBird, or TLS reverse proxy")
	}
	if s.opts.GeneratedSecret != "" {
		fmt.Printf("initial login password: %s\n", s.opts.GeneratedSecret)
	}

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return srv.Shutdown(shutCtx)
	case err := <-errCh:
		return err
	}
}

func (s *Server) withSecurityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.loopback && !isLoopbackHostHeader(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws: wss:; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func isLoopbackHostHeader(hostHdr string) bool {
	if hostHdr == "" {
		return true
	}
	host := hostHdr
	if h, _, err := net.SplitHostPort(hostHdr); err == nil {
		host = h
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) guardCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Second))
		if r.Header.Get("X-Taka-Requested-With") != "1" {
			writeJSONError(w, http.StatusForbidden, "missing CSRF header")
			return
		}
		next(w, r)
	}
}

func (s *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Second))
		if !s.isAuthorized(r) {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Server) guardMutate(timeout time.Duration, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout))
		if r.Header.Get("X-Taka-Requested-With") != "1" {
			writeJSONError(w, http.StatusForbidden, "missing CSRF header")
			return
		}
		if !s.isAuthorized(r) {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Server) guardSSE(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAuthorized(r) {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Server) isAuthorized(r *http.Request) bool {
	if s.opts.NoAuth {
		return true
	}
	c, err := r.Cookie(auth.CookieName)
	if err == nil && auth.VerifyCookie(s.opts.Config.CookieSecret, c.Value) {
		return true
	}
	if hdr := r.Header.Get("Authorization"); strings.HasPrefix(hdr, "Bearer ") {
		tok := strings.TrimPrefix(hdr, "Bearer ")
		if s.opts.Config.TokenHash != "" && auth.VerifyToken(tok, s.opts.Config.TokenHash) {
			return true
		}
	}
	return false
}

func (s *Server) defaultContext() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.opts.DefaultContext
}

func (s *Server) setDefaultContext(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opts.DefaultContext = name
}

func (s *Server) dockerClient(r *http.Request) (docker.Client, docker.Context, error) {
	ctxName := strings.TrimSpace(r.URL.Query().Get("ctx"))
	if ctxName == "" {
		ctxName = s.defaultContext()
	}
	if ctxName != "" && ctxName != "env" {
		if err := docker.ValidateContextName(ctxName); err != nil {
			return nil, docker.Context{}, err
		}
	}
	_, active, err := docker.DiscoverContexts(ctxName)
	if err != nil {
		return nil, docker.Context{}, err
	}
	return docker.NewClient(active), active, nil
}
