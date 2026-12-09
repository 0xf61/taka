package docker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const RegistryPrefix = "ghcr.io/0xf61/taka:"

// Presets maps short taka image names to their GHCR image references.
var Presets = map[string]string{
	"pwnbox": RegistryPrefix + "pwnbox",
	"kali":   RegistryPrefix + "kali",
	"arch":   RegistryPrefix + "arch",
	"alpine": RegistryPrefix + "alpine",
}

// Client abstracts Docker Engine operations across Unix socket and CLI contexts.
type Client interface {
	Ping(ctx context.Context) (string, error)
	ListContainers(ctx context.Context, all bool) ([]Container, error)
	InspectContainer(ctx context.Context, id string) (ContainerDetail, error)
	ContainerStats(ctx context.Context, id string) (Stats, error)
	ContainerLogs(ctx context.Context, id string, tail int) ([]string, error)
	StartContainer(ctx context.Context, id string) error
	StopContainer(ctx context.Context, id string) error
	RemoveContainer(ctx context.Context, id string, force bool) error
	ListNetworks(ctx context.Context) ([]Network, error)
	CreateNetwork(ctx context.Context, name, driver, subnet string, internal bool) (Network, error)
	ConnectNetwork(ctx context.Context, networkID, containerID string) error
	DisconnectNetwork(ctx context.Context, networkID, containerID string) error
	RemoveNetwork(ctx context.Context, networkID string) error
	ListImages(ctx context.Context) ([]Image, error)
	Events(ctx context.Context) (<-chan Event, <-chan error)
}

// NewClient constructs a Client for the given Docker Context.
func NewClient(dc Context) Client {
	if dc.Transport == TransportUnix {
		sock := strings.TrimPrefix(dc.Host, "unix://")
		if sock == "" {
			sock = "/var/run/docker.sock"
		}
		return newUnixClient(sock)
	}
	return newCLIClient(dc.Name)
}

// ResolveImage maps a preset name ("pwnbox", "kali", ...) or full image ref.
func ResolveImage(presetOrImg string) (string, string, error) {
	if presetOrImg == "" {
		return Presets["pwnbox"], "pwnbox", nil
	}
	if full, ok := Presets[presetOrImg]; ok {
		return full, presetOrImg, nil
	}
	if err := ValidateImage(presetOrImg); err != nil {
		return "", "", err
	}
	return presetOrImg, "", nil
}

// PresetFromImage returns the preset name if tag matches ghcr.io/0xf61/taka:<preset>.
func PresetFromImage(tag string) string {
	for name, ref := range Presets {
		if tag == ref {
			return name
		}
	}
	return ""
}

// UseContext switches the global default Docker context via `docker context use`.
func UseContext(ctx context.Context, name string) error {
	if err := ValidateContextName(name); err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, "docker", "context", "use", name).CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker context use: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// RunContainer launches a new container via `docker run` using validated arguments.
func RunContainer(ctx context.Context, dc Context, spec RunSpec) (string, error) {
	args, err := buildRunArgs(dc, spec)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	if !spec.Detach {
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return "", cmd.Run()
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker run: %s", strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func buildRunArgs(dc Context, spec RunSpec) ([]string, error) {
	imgRef, preset, err := resolveSpecImage(spec)
	if err != nil {
		return nil, err
	}
	args := append(contextPrefixArgs(dc), "run", "--label", "taka.managed=true")
	if preset != "" {
		args = append(args, "--label", "taka.preset="+preset)
	}
	args, err = appendRuntimeArgs(args, spec)
	if err != nil {
		return nil, err
	}
	args, err = appendMountArgs(args, spec)
	if err != nil {
		return nil, err
	}
	return append(args, imgRef), nil
}

func appendRuntimeArgs(args []string, spec RunSpec) ([]string, error) {
	if spec.Detach {
		args = append(args, "-d", "-it")
	} else {
		args = append(args, "-it")
	}
	if spec.Remove {
		args = append(args, "--rm")
	}
	if spec.Name != "" {
		if err := ValidateName(spec.Name); err != nil {
			return nil, err
		}
		args = append(args, "--name", "taka-"+strings.TrimPrefix(spec.Name, "taka-"), "--hostname", spec.Name)
	}
	if spec.Network != "" {
		if err := ValidateName(spec.Network); err != nil {
			return nil, err
		}
		args = append(args, "--network", spec.Network)
	}
	if spec.VPN {
		args = append(args, "--cap-add=NET_ADMIN", "--device=/dev/net/tun:/dev/net/tun")
	}
	if spec.Port > 0 && spec.Port <= 65535 {
		bindHost := "127.0.0.1"
		if net.ParseIP(spec.BindHost) != nil {
			bindHost = spec.BindHost
		}
		args = append(args, "-p", fmt.Sprintf("%s:%d:1337", bindHost, spec.Port))
	}
	for _, envName := range spec.Env {
		if err := ValidateEnvName(envName); err != nil {
			return nil, err
		}
		if _, ok := os.LookupEnv(envName); ok {
			args = append(args, "-e", envName)
		}
	}
	return args, nil
}

func appendMountArgs(args []string, spec RunSpec) ([]string, error) {
	if spec.Workdir != "" {
		clean, err := ValidateHostPath(spec.Workdir)
		if err != nil {
			return nil, err
		}
		args = append(args, "-v", clean+":/workspace", "-w", "/workspace")
	}
	for hostPath, contPath := range spec.Wordlists {
		cleanHost, err := ValidateHostPath(hostPath)
		if err != nil {
			return nil, err
		}
		if contPath == "" || !strings.HasPrefix(contPath, "/") || strings.ContainsAny(contPath, ":\x00\n\r") {
			return nil, errors.New("invalid container wordlist path")
		}
		args = append(args, "-v", cleanHost+":"+filepath.Clean(contPath)+":ro")
	}
	return args, nil
}

func resolveSpecImage(spec RunSpec) (string, string, error) {
	if spec.Image != "" {
		return ResolveImage(spec.Image)
	}
	return ResolveImage(spec.Preset)
}

// TerminalOpts configures an interactive container terminal session.
type TerminalOpts struct {
	Record bool
	Raw    bool
	Shell  string
}

// TerminalExecArgs builds `docker exec` arguments for an interactive container
// terminal, dropping to pwnbox when present and wrapping tmux with asciinema
// when Record is true.
func TerminalExecArgs(dc Context, containerID string, opts TerminalOpts) []string {
	args := contextPrefixArgs(dc)
	if opts.Raw {
		shell := opts.Shell
		if shell == "" {
			shell = "/usr/bin/fish"
		}
		return append(args, "exec", "-it", "-e", "TERM=xterm-256color", containerID, "sh", "-c",
			`if [ -x "$1" ]; then exec "$1"; elif command -v fish >/dev/null 2>&1; then exec fish; elif command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi`,
			"_", shell)
	}

	var innerScript string
	if opts.Record {
		innerScript = `if command -v asciinema >/dev/null 2>&1 && command -v tmux >/dev/null 2>&1; then
  cast_dir="$HOME/.taka-casts"
  if mkdir -p "$cast_dir" 2>/dev/null && [ -w "$cast_dir" ]; then
    host=$(hostname 2>/dev/null || echo taka)
    ts=$(date +%Y%m%d-%H%M%S)
    cast="$cast_dir/${host}-${ts}-$$.cast"
    exec asciinema rec -i 1 -c "tmux -2u new-session -A -s taka" "$cast"
  fi
fi
if command -v tmux >/dev/null 2>&1; then
  exec tmux -2u new-session -A -s taka
elif command -v fish >/dev/null 2>&1; then
  exec fish
elif command -v bash >/dev/null 2>&1; then
  exec bash
else
  exec sh
fi`
	} else {
		innerScript = `if command -v tmux >/dev/null 2>&1; then
  exec tmux -2u new-session -A -s taka
elif command -v fish >/dev/null 2>&1; then
  exec fish
elif command -v bash >/dev/null 2>&1; then
  exec bash
else
  exec sh
fi`
	}

	shellScript := `if [ "$(id -u)" = "0" ] && id -u pwnbox >/dev/null 2>&1; then
  export HOME=/home/pwnbox USER=pwnbox LOGNAME=pwnbox
  PATH="/home/pwnbox/.local/bin:$PATH"
  export PATH
  cwd=$(pwd 2>/dev/null || echo /)
  if [ "$cwd" = "/" ] || [ "$cwd" = "/root" ]; then
    cd /home/pwnbox 2>/dev/null || true
  fi
  if command -v setpriv >/dev/null 2>&1; then
    exec setpriv --reuid="$(id -u pwnbox)" --regid="$(id -g pwnbox)" --init-groups sh -c "$1" taka-term
  fi
  exec su -s /bin/sh pwnbox -c "$1"
fi
eval "$1"`

	return append(args, "exec", "-it", "-e", "TERM=xterm-256color", containerID, "sh", "-c", shellScript, "taka-term", innerScript)
}

// ExecInteractive attaches an interactive shell inside a running container.
func ExecInteractive(ctx context.Context, dc Context, containerID string, opts TerminalOpts) error {
	if err := ValidateName(containerID); err != nil {
		return err
	}
	if opts.Raw {
		shell := opts.Shell
		if shell == "" {
			shell = "/usr/bin/fish"
		}
		if err := ValidateShell(shell); err != nil {
			return err
		}
	}
	args := TerminalExecArgs(dc, containerID, opts)
	cmd := dockerRawCmd(ctx, dc, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// PullImage pulls a preset or image reference via `docker pull`.
func PullImage(ctx context.Context, dc Context, target string) error {
	imgRef, _, err := ResolveImage(target)
	if err != nil {
		return err
	}
	args := append(contextPrefixArgs(dc), "pull", imgRef)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// PullImageOutput pulls a preset or image reference and returns the resolved ref or a detailed error.
func PullImageOutput(ctx context.Context, dc Context, target string) (string, error) {
	imgRef, _, err := ResolveImage(target)
	if err != nil {
		return "", err
	}
	cmd := dockerCmd(ctx, dc, "pull", imgRef)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("docker pull %s: %s", imgRef, msg)
	}
	return imgRef, nil
}

// PullImageStream pulls a preset or image reference and streams output lines to onLine.
func PullImageStream(ctx context.Context, dc Context, target string, onLine func(string)) (string, bool, error) {
	imgRef, _, err := ResolveImage(target)
	if err != nil {
		return "", false, err
	}
	cmd := dockerCmd(ctx, dc, "pull", imgRef)
	pr, pw, pipeErr := os.Pipe()
	if pipeErr != nil {
		ref, err := PullImageOutput(ctx, dc, target)
		return ref, true, err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return "", false, fmt.Errorf("docker pull %s: %w", imgRef, err)
	}
	_ = pw.Close()

	updated := true
	var lastLines []string
	buf := make([]byte, 4096)
	var cur strings.Builder
	flushLine := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if strings.Contains(s, "Image is up to date") {
			updated = false
		}
		lastLines = append(lastLines, s)
		if len(lastLines) > 12 {
			lastLines = lastLines[len(lastLines)-12:]
		}
		if onLine != nil {
			onLine(s)
		}
	}
	for {
		n, rerr := pr.Read(buf)
		if n > 0 {
			for _, b := range buf[:n] {
				if b == '\n' || b == '\r' {
					flushLine(cur.String())
					cur.Reset()
				} else {
					cur.WriteByte(b)
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	flushLine(cur.String())
	_ = pr.Close()

	if err := cmd.Wait(); err != nil {
		msg := strings.Join(lastLines, " | ")
		if msg == "" {
			msg = err.Error()
		}
		return "", false, fmt.Errorf("docker pull %s: %s", imgRef, msg)
	}
	return imgRef, updated, nil
}

// FindFreePort finds an available local TCP port starting from preferred.
func FindFreePort(preferred int) int {
	if preferred > 0 {
		if ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(preferred)); err == nil {
			_ = ln.Close()
			return preferred
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 1337
	}
	defer ln.Close()
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		return addr.Port
	}
	return 1337
}

func contextPrefixArgs(dc Context) []string {
	if dc.Name == "" || dc.Name == "env" {
		return nil
	}
	return []string{"--context", dc.Name}
}

func dockerCmd(ctx context.Context, dc Context, args ...string) *exec.Cmd {
	prefix := contextPrefixArgs(dc)
	full := make([]string, 0, len(prefix)+len(args))
	full = append(full, prefix...)
	full = append(full, args...)
	return dockerRawCmd(ctx, dc, full...)
}

// DockerRawCmd builds an *exec.Cmd for `docker` with pre-built args and strips
// DOCKER_HOST/DOCKER_CONTEXT when targeting a named context.
func DockerRawCmd(ctx context.Context, dc Context, fullArgs ...string) *exec.Cmd {
	return dockerRawCmd(ctx, dc, fullArgs...)
}

func dockerRawCmd(ctx context.Context, dc Context, fullArgs ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", fullArgs...)
	if dc.Name != "" && dc.Name != "env" {
		env := make([]string, 0, len(os.Environ()))
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "DOCKER_HOST=") || strings.HasPrefix(kv, "DOCKER_CONTEXT=") {
				continue
			}
			env = append(env, kv)
		}
		cmd.Env = env
	}
	return cmd
}
