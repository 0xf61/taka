package docker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type dockerConfig struct {
	CurrentContext string `json:"currentContext"`
}

type contextMeta struct {
	Name     string `json:"Name"`
	Metadata struct {
		Description string `json:"Description"`
	} `json:"Metadata"`
	Endpoints map[string]struct {
		Host string `json:"Host"`
	} `json:"Endpoints"`
}

// DiscoverContexts lists Docker contexts and identifies the active one
// following Docker CLI precedence: explicit > DOCKER_HOST > DOCKER_CONTEXT > config.json > default.
func DiscoverContexts(explicit string) ([]Context, Context, error) {
	dockerDir := dockerConfigDir()
	cfgContext := readCurrentContext(dockerDir)
	envHost := strings.TrimSpace(os.Getenv("DOCKER_HOST"))
	envCtx := strings.TrimSpace(os.Getenv("DOCKER_CONTEXT"))

	if explicit != "" && explicit != "env" {
		if err := ValidateContextName(explicit); err != nil {
			return nil, Context{}, err
		}
	}
	if envCtx != "" {
		if err := ValidateContextName(envCtx); err != nil {
			return nil, Context{}, fmt.Errorf("DOCKER_CONTEXT: %w", err)
		}
	}

	activeName := resolveActiveName(explicit, envHost, envCtx, cfgContext)
	contexts := loadMetaContexts(dockerDir)
	contexts = ensureDefaultContext(contexts)

	if envHost != "" && explicit == "" {
		return buildEnvHostContexts(contexts, envHost)
	}

	var active Context
	for i := range contexts {
		if contexts[i].Name == activeName {
			contexts[i].Active = true
			active = contexts[i]
		}
	}
	if active.Name == "" {
		if explicit != "" {
			return nil, Context{}, fmt.Errorf("docker context %q not found", explicit)
		}
		active = contexts[0]
		contexts[0].Active = true
	}
	return contexts, active, nil
}

func resolveActiveName(explicit, envHost, envCtx, cfgCtx string) string {
	if explicit != "" {
		return explicit
	}
	if envHost != "" {
		return "env"
	}
	if envCtx != "" {
		return envCtx
	}
	if cfgCtx != "" {
		return cfgCtx
	}
	return "default"
}

func buildEnvHostContexts(contexts []Context, envHost string) ([]Context, Context, error) {
	envEntry := Context{
		Name:        "env",
		Host:        envHost,
		Description: "DOCKER_HOST override",
		Transport:   classifyHost(envHost),
		Active:      true,
	}
	out := append([]Context{envEntry}, contexts...)
	return out, envEntry, nil
}

func dockerConfigDir() string {
	if v := strings.TrimSpace(os.Getenv("DOCKER_CONFIG")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".docker")
}

func readCurrentContext(dockerDir string) string {
	if dockerDir == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dockerDir, "config.json"))
	if err != nil {
		return ""
	}
	var cfg dockerConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.CurrentContext)
}

func loadMetaContexts(dockerDir string) []Context {
	if dockerDir == "" {
		return nil
	}
	pattern := filepath.Join(dockerDir, "contexts", "meta", "*", "meta.json")
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	var out []Context
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var meta contextMeta
		if err := json.Unmarshal(data, &meta); err != nil || ValidateContextName(meta.Name) != nil {
			continue
		}
		host := meta.Endpoints["docker"].Host
		out = append(out, Context{
			Name:        meta.Name,
			Host:        host,
			Description: meta.Metadata.Description,
			Transport:   classifyHost(host),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func ensureDefaultContext(list []Context) []Context {
	for _, c := range list {
		if c.Name == "default" {
			return list
		}
	}
	sock := defaultSocketURI()
	def := Context{
		Name:        "default",
		Host:        sock,
		Description: "Default Docker socket",
		Transport:   TransportUnix,
	}
	return append([]Context{def}, list...)
}

func defaultSocketURI() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		p := filepath.Join(xdg, "docker.sock")
		if _, err := os.Stat(p); err == nil {
			return "unix://" + p
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		orb := filepath.Join(home, ".orbstack", "run", "docker.sock")
		if _, err := os.Stat(orb); err == nil {
			return "unix://" + orb
		}
	}
	return "unix:///var/run/docker.sock"
}

func classifyHost(host string) TransportKind {
	if host == "" || strings.HasPrefix(host, "unix://") {
		return TransportUnix
	}
	return TransportCLI
}

// ContextMetaDir returns the expected meta hash directory name for a context.
func ContextMetaDir(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:])
}
