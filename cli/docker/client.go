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
		args = append(args, "-d")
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
		args = append(args, "-p", fmt.Sprintf("127.0.0.1:%d:1337", spec.Port))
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

// ExecInteractive attaches an interactive shell inside a running container.
func ExecInteractive(ctx context.Context, dc Context, containerID, shell string) error {
	if err := ValidateName(containerID); err != nil {
		return err
	}
	if shell == "" {
		shell = "/usr/bin/fish"
	}
	if err := ValidateShell(shell); err != nil {
		return err
	}
	args := append(contextPrefixArgs(dc), "exec", "-it", containerID, "sh", "-c",
		`if [ -x "$1" ]; then exec "$1"; elif command -v fish >/dev/null 2>&1; then exec fish; elif command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi`,
		"_", shell)
	cmd := exec.CommandContext(ctx, "docker", args...)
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
