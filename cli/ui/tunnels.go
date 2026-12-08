package ui

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xf61/taka/cli/docker"
)

// Tunnel describes an active local-to-container port forward.
type Tunnel struct {
	ID            string `json:"id"`
	Context       string `json:"context"`
	ContainerID   string `json:"container_id"`
	ContainerName string `json:"container_name"`
	ContainerIP   string `json:"container_ip,omitempty"`
	TargetPort    int    `json:"target_port"`
	LocalPort     int    `json:"local_port"`
	ListenAddr    string `json:"listen_addr"`
	Mode          string `json:"mode"`
	Active        bool   `json:"active"`
	CreatedAt     int64  `json:"created_at"`

	cancel context.CancelFunc
}

type tunnelManager struct {
	mu      sync.Mutex
	tunnels map[string]*Tunnel
}

func newTunnelManager() *tunnelManager {
	return &tunnelManager{tunnels: make(map[string]*Tunnel)}
}

func (m *tunnelManager) list() []Tunnel {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Tunnel, 0, len(m.tunnels))
	for _, t := range m.tunnels {
		if t.Active {
			out = append(out, *t)
		}
	}
	return out
}

func (m *tunnelManager) add(t *Tunnel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tunnels[t.ID] = t
}

func (m *tunnelManager) remove(id string) bool {
	m.mu.Lock()
	t, ok := m.tunnels[id]
	if ok {
		t.Active = false
		delete(m.tunnels, id)
	}
	m.mu.Unlock()
	if ok && t.cancel != nil {
		t.cancel()
	}
	return ok
}

func (m *tunnelManager) closeAll() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.tunnels))
	for id, t := range m.tunnels {
		t.Active = false
		if t.cancel != nil {
			cancels = append(cancels, t.cancel)
		}
		delete(m.tunnels, id)
	}
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func (s *Server) handleListTunnels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.tunnels.list())
}

func (s *Server) handleCreateTunnel(w http.ResponseWriter, r *http.Request) {
	client, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		ContainerID string `json:"container_id"`
		TargetPort  int    `json:"target_port"`
		LocalPort   int    `json:"local_port"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := docker.ValidateName(body.ContainerID); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.TargetPort <= 0 || body.TargetPort > 65535 {
		writeJSONError(w, http.StatusBadRequest, "invalid target_port")
		return
	}
	if body.LocalPort < 0 || body.LocalPort > 65535 {
		writeJSONError(w, http.StatusBadRequest, "invalid local_port")
		return
	}

	detail, err := client.InspectContainer(r.Context(), body.ContainerID)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	containerIP := firstContainerIP(detail.IPs)

	// If user entered a published host port (e.g. 8888 from 8888->8080),
	// map target_port to the container's actual PrivatePort (8080) while keeping local_port=8888.
	targetPort := body.TargetPort
	startPort := body.LocalPort
	if startPort == 0 {
		startPort = body.TargetPort
	}
	hasPrivate := false
	for _, p := range detail.Ports {
		if p.PrivatePort == body.TargetPort {
			hasPrivate = true
			break
		}
	}
	if !hasPrivate {
		for _, p := range detail.Ports {
			if p.PublicPort == body.TargetPort && p.PrivatePort > 0 {
				targetPort = p.PrivatePort
				break
			}
		}
	}

	bindHost := s.tunnelBindHost()
	localPort, ln, err := findFreeListenPort(bindHost, startPort)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	tCtx, cancel := context.WithCancel(context.Background())
	t := &Tunnel{
		ID:            randomTunnelID(),
		Context:       dc.Name,
		ContainerID:   detail.ID,
		ContainerName: detail.Name,
		ContainerIP:   containerIP,
		TargetPort:    targetPort,
		LocalPort:     localPort,
		ListenAddr:    net.JoinHostPort(s.displayTunnelHost(r), strconv.Itoa(localPort)),
		Active:        true,
		CreatedAt:     time.Now().Unix(),
		cancel:        cancel,
	}

	if strings.HasPrefix(dc.Host, "ssh://") && containerIP != "" {
		_ = ln.Close()
		t.Mode = "ssh"
		if err := s.startSSHTunnel(tCtx, dc, bindHost, t); err != nil {
			cancel()
			writeJSONError(w, http.StatusBadGateway, err.Error())
			return
		}
	} else {
		t.Mode = "exec"
		s.startExecTunnel(tCtx, dc, ln, t)
	}

	s.tunnels.add(t)
	writeJSON(w, http.StatusCreated, *t)
}

func (s *Server) handleDeleteTunnel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.tunnels.remove(id) {
		writeJSONError(w, http.StatusNotFound, "tunnel not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) tunnelBindHost() string {
	return "127.0.0.1"
}

func (s *Server) displayTunnelHost(_ *http.Request) string {
	return "127.0.0.1"
}

func findFreeListenPort(bindHost string, start int) (int, net.Listener, error) {
	for p := start; p < start+100 && p <= 65535; p++ {
		ln, err := net.Listen("tcp", net.JoinHostPort(bindHost, strconv.Itoa(p)))
		if err == nil {
			return p, ln, nil
		}
	}
	return 0, nil, fmt.Errorf("no free port found near %d", start)
}

func (s *Server) startSSHTunnel(ctx context.Context, dc docker.Context, bindHost string, t *Tunnel) error {
	u, err := url.Parse(dc.Host)
	if err != nil || u.Hostname() == "" {
		return errors.New("invalid ssh host")
	}
	dest := u.Hostname()
	if u.User != nil && u.User.Username() != "" {
		dest = u.User.Username() + "@" + dest
	}
	fwd := fmt.Sprintf("%s:%d:%s:%d", bindHost, t.LocalPort, t.ContainerIP, t.TargetPort)
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=30",
		"-N", "-L", fwd,
	}
	if p := u.Port(); p != "" {
		args = append(args, "-p", p)
	}
	args = append(args, "--", dest)

	cmd := exec.CommandContext(ctx, "ssh", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	select {
	case err := <-waitDone:
		msg := strings.TrimSpace(stderr.String())
		if msg == "" && err != nil {
			msg = err.Error()
		}
		if msg == "" {
			msg = "ssh tunnel exited unexpectedly"
		}
		return errors.New(msg)
	case <-time.After(450 * time.Millisecond):
		go func() {
			<-waitDone
			s.tunnels.remove(t.ID)
		}()
		return nil
	}
}

func (s *Server) startExecTunnel(ctx context.Context, dc docker.Context, ln net.Listener, t *Tunnel) {
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	go func() {
		defer s.tunnels.remove(t.ID)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go pipeExecConn(ctx, dc, t.ContainerID, t.TargetPort, conn)
		}
	}()
}

func pipeExecConn(ctx context.Context, dc docker.Context, id string, port int, conn net.Conn) {
	defer conn.Close()
	script := `if command -v socat >/dev/null 2>&1; then
  exec socat STDIO "TCP:127.0.0.1:$1"
elif command -v nc >/dev/null 2>&1; then
  exec nc 127.0.0.1 "$1"
else
  exec python3 -c 'import socket,sys,os,select
s=socket.create_connection(("127.0.0.1",int(sys.argv[1])))
f=s.fileno()
while True:
  r,_,_=select.select([0,f],[],[])
  if 0 in r:
    d=os.read(0,8192)
    if not d: break
    s.sendall(d)
  if f in r:
    d=s.recv(8192)
    if not d: break
    os.write(1,d)' "$1"
fi`
	var args []string
	if dc.Transport == docker.TransportCLI && dc.Name != "" && dc.Name != "env" {
		args = append(args, "--context", dc.Name)
	}
	args = append(args, "exec", "-i", id, "sh", "-c", script, "taka-fwd", strconv.Itoa(port))

	cmd := exec.CommandContext(ctx, "docker", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		return
	}
	go func() {
		_, _ = io.Copy(stdin, conn)
		_ = stdin.Close()
	}()
	_, _ = io.Copy(conn, stdout)
	_ = cmd.Wait()
}

func firstContainerIP(ips map[string]string) string {
	if ip := ips["bridge"]; ip != "" {
		return ip
	}
	for _, ip := range ips {
		if ip != "" {
			return ip
		}
	}
	return ""
}

func randomTunnelID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "tun_" + hex.EncodeToString(b[:])
}
