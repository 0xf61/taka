package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

type cliClient struct {
	contextName string
}

func newCLIClient(contextName string) *cliClient {
	return &cliClient{contextName: contextName}
}

func (c *cliClient) run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := dockerCmd(ctx, Context{Name: c.contextName}, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), fmt.Errorf("docker %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.Bytes(), nil
}

func (c *cliClient) Ping(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "version", "--format", "{{.Server.APIVersion}}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (c *cliClient) ListContainers(ctx context.Context, all bool) ([]Container, error) {
	args := []string{"ps", "--no-trunc", "--format", "{{json .}}"}
	if all {
		args = []string{"ps", "-a", "--no-trunc", "--format", "{{json .}}"}
	}
	out, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	list := make([]Container, 0)
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var row struct {
			ID       string `json:"ID"`
			Names    string `json:"Names"`
			Image    string `json:"Image"`
			State    string `json:"State"`
			Status   string `json:"Status"`
			Ports    string `json:"Ports"`
			Networks string `json:"Networks"`
			Labels   string `json:"Labels"`
		}
		if json.Unmarshal(sc.Bytes(), &row) != nil {
			continue
		}
		var nets []string
		if row.Networks != "" {
			nets = strings.Split(row.Networks, ",")
			sort.Strings(nets)
		}
		ports, tuxee := parseCLIVersionPorts(row.Ports)
		list = append(list, Container{
			ID:       row.ID,
			ShortID:  shortID(row.ID),
			Name:     row.Names,
			Image:    row.Image,
			State:    strings.ToLower(row.State),
			Status:   row.Status,
			Ports:    ports,
			Networks: nets,
			TuxeeURL: tuxee,
			Managed:  hasLabel(row.Labels, "taka.managed=true"),
		})
	}
	return list, sc.Err()
}

func (c *cliClient) InspectContainer(ctx context.Context, id string) (ContainerDetail, error) {
	if err := ValidateName(id); err != nil {
		return ContainerDetail{}, err
	}
	out, err := c.run(ctx, "inspect", id)
	if err != nil {
		return ContainerDetail{}, err
	}
	var arr []struct {
		ID    string `json:"Id"`
		Name  string `json:"Name"`
		State struct {
			Status string `json:"Status"`
		} `json:"State"`
		Config struct {
			Image      string            `json:"Image"`
			Cmd        []string          `json:"Cmd"`
			Entrypoint []string          `json:"Entrypoint"`
			Env        []string          `json:"Env"`
			Labels     map[string]string `json:"Labels"`
			Tty        bool              `json:"Tty"`
		} `json:"Config"`
		Mounts []struct {
			Type        string `json:"Type"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
		NetworkSettings struct {
			Ports    map[string][]struct{ HostIP, HostPort string } `json:"Ports"`
			Networks map[string]struct {
				IPAddress string `json:"IPAddress"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.Unmarshal(out, &arr); err != nil || len(arr) == 0 {
		return ContainerDetail{}, fmt.Errorf("inspect parse failed")
	}
	raw := arr[0]
	ips := make(map[string]string, len(raw.NetworkSettings.Networks))
	var nets []string
	for k, v := range raw.NetworkSettings.Networks {
		nets = append(nets, k)
		ips[k] = v.IPAddress
	}
	sort.Strings(nets)
	var mounts []Mount
	for _, m := range raw.Mounts {
		mounts = append(mounts, Mount{Type: m.Type, Source: m.Source, Destination: m.Destination, ReadOnly: !m.RW})
	}
	ports, tuxee := parseInspectPorts(raw.NetworkSettings.Ports)
	return ContainerDetail{
		Container: Container{
			ID:       raw.ID,
			ShortID:  shortID(raw.ID),
			Name:     strings.TrimPrefix(raw.Name, "/"),
			Image:    raw.Config.Image,
			State:    strings.ToLower(raw.State.Status),
			Ports:    ports,
			Networks: nets,
			TuxeeURL: tuxee,
			Managed:  raw.Config.Labels["taka.managed"] == "true",
		},
		Cmd:        raw.Config.Cmd,
		Entrypoint: raw.Config.Entrypoint,
		Env:        raw.Config.Env,
		Mounts:     mounts,
		Labels:     raw.Config.Labels,
		IPs:        ips,
		TTY:        raw.Config.Tty,
	}, nil
}

func (c *cliClient) ContainerStats(ctx context.Context, id string) (Stats, error) {
	if err := ValidateName(id); err != nil {
		return Stats{}, err
	}
	out, err := c.run(ctx, "stats", "--no-stream", "--format", "{{json .}}", id)
	if err != nil {
		return Stats{}, err
	}
	var row struct {
		CPUPerc  string `json:"CPUPerc"`
		MemUsage string `json:"MemUsage"`
		MemPerc  string `json:"MemPerc"`
		NetIO    string `json:"NetIO"`
		PIDs     string `json:"PIDs"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &row); err != nil {
		return Stats{}, err
	}
	cpu, _ := strconv.ParseFloat(strings.TrimSuffix(row.CPUPerc, "%"), 64)
	mem, _ := strconv.ParseFloat(strings.TrimSuffix(row.MemPerc, "%"), 64)
	pids, _ := strconv.ParseUint(row.PIDs, 10, 64)
	memUsed, memLimit := parseSizePair(row.MemUsage)
	rx, tx := parseSizePair(row.NetIO)
	return Stats{
		CPUPercent: cpu,
		MemUsed:    memUsed,
		MemLimit:   memLimit,
		MemPercent: mem,
		NetRxBytes: rx,
		NetTxBytes: tx,
		PIDs:       pids,
	}, nil
}

func (c *cliClient) ContainerLogs(ctx context.Context, id string, tail int) ([]string, error) {
	if err := ValidateName(id); err != nil {
		return nil, err
	}
	if tail <= 0 {
		tail = 200
	}
	out, err := c.run(ctx, "logs", "--tail", strconv.Itoa(tail), id)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return []string{}, nil
	}
	return lines, nil
}

func (c *cliClient) StartContainer(ctx context.Context, id string) error {
	if err := ValidateName(id); err != nil {
		return err
	}
	_, err := c.run(ctx, "start", id)
	return err
}

func (c *cliClient) StopContainer(ctx context.Context, id string) error {
	if err := ValidateName(id); err != nil {
		return err
	}
	_, err := c.run(ctx, "stop", "-t", "5", id)
	return err
}

func (c *cliClient) RemoveContainer(ctx context.Context, id string, force bool) error {
	if err := ValidateName(id); err != nil {
		return err
	}
	if force {
		_, err := c.run(ctx, "rm", "-f", id)
		return err
	}
	_, err := c.run(ctx, "rm", id)
	return err
}

func (c *cliClient) ListNetworks(ctx context.Context) ([]Network, error) {
	out, err := c.run(ctx, "network", "ls", "-q")
	if err != nil {
		return nil, err
	}
	var ids []string
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		id := strings.TrimSpace(sc.Text())
		if id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return make([]Network, 0), nil
	}
	inspectOut, err := c.run(ctx, append([]string{"network", "inspect"}, ids...)...)
	if err != nil {
		return nil, err
	}
	return parseNetworksJSON(inspectOut)
}

func (c *cliClient) CreateNetwork(ctx context.Context, name, driver, subnet string, internal bool) (Network, error) {
	if err := ValidateName(name); err != nil {
		return Network{}, err
	}
	if driver == "" {
		driver = "bridge"
	}
	if err := ValidateDriver(driver); err != nil {
		return Network{}, err
	}
	if err := ValidateCIDR(subnet); err != nil {
		return Network{}, err
	}
	args := []string{"network", "create", "--driver", driver}
	if subnet != "" {
		args = append(args, "--subnet", subnet)
	}
	if internal {
		args = append(args, "--internal")
	}
	args = append(args, name)
	out, err := c.run(ctx, args...)
	if err != nil {
		return Network{}, err
	}
	id := strings.TrimSpace(string(out))
	if len(id) > 12 {
		id = id[:12]
	}
	return Network{ID: id, Name: name, Driver: driver, Subnet: subnet, Internal: internal}, nil
}

func (c *cliClient) ConnectNetwork(ctx context.Context, networkID, containerID string) error {
	if err := ValidateName(networkID); err != nil {
		return err
	}
	if err := ValidateName(containerID); err != nil {
		return err
	}
	_, err := c.run(ctx, "network", "connect", networkID, containerID)
	return err
}

func (c *cliClient) DisconnectNetwork(ctx context.Context, networkID, containerID string) error {
	if err := ValidateName(networkID); err != nil {
		return err
	}
	if err := ValidateName(containerID); err != nil {
		return err
	}
	_, err := c.run(ctx, "network", "disconnect", networkID, containerID)
	return err
}

func (c *cliClient) RemoveNetwork(ctx context.Context, networkID string) error {
	if err := ValidateName(networkID); err != nil {
		return err
	}
	_, err := c.run(ctx, "network", "rm", networkID)
	return err
}

func (c *cliClient) ListImages(ctx context.Context) ([]Image, error) {
	out, err := c.run(ctx, "images", "--digests", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	list := make([]Image, 0)
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		var row struct {
			ID         string `json:"ID"`
			Repository string `json:"Repository"`
			Tag        string `json:"Tag"`
			Digest     string `json:"Digest"`
			Size       string `json:"Size"`
		}
		if json.Unmarshal(sc.Bytes(), &row) != nil {
			continue
		}
		var tags []string
		preset := ""
		if row.Repository != "" && row.Repository != "<none>" && row.Tag != "" && row.Tag != "<none>" {
			ref := row.Repository + ":" + row.Tag
			tags = []string{ref}
			preset = PresetFromImage(ref)
		}
		var digests []string
		if row.Digest != "" && row.Digest != "<none>" && row.Repository != "" && row.Repository != "<none>" {
			digests = []string{row.Repository + "@" + row.Digest}
		}
		list = append(list, Image{
			ID:          row.ID,
			Tags:        tags,
			RepoDigests: digests,
			Size:        int64(parseHumanBytes(row.Size)),
			Preset:      preset,
		})
	}
	return list, sc.Err()
}

func (c *cliClient) Events(ctx context.Context) (<-chan Event, <-chan error) {
	evCh := make(chan Event, 32)
	errCh := make(chan error, 1)
	go func() {
		defer close(evCh)
		defer close(errCh)
		cmd := dockerCmd(ctx, Context{Name: c.contextName}, "events", "--format", "{{json .}}")
		cmd.WaitDelay = 2 * time.Second
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			errCh <- err
			return
		}
		if err := cmd.Start(); err != nil {
			errCh <- err
			return
		}
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			var raw struct {
				Type   string `json:"Type"`
				Action string `json:"Action"`
				Time   int64  `json:"time"`
				Actor  struct {
					ID         string            `json:"ID"`
					Attributes map[string]string `json:"Attributes"`
				} `json:"Actor"`
			}
			if json.Unmarshal(sc.Bytes(), &raw) != nil {
				continue
			}
			select {
			case evCh <- Event{Type: raw.Type, Action: raw.Action, ID: raw.Actor.ID, Name: raw.Actor.Attributes["name"], Time: raw.Time}:
			case <-ctx.Done():
				_ = cmd.Wait()
				return
			}
		}
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			errCh <- err
		}
	}()
	return evCh, errCh
}

func hasLabel(labels, want string) bool {
	for _, part := range strings.Split(labels, ",") {
		if strings.TrimSpace(part) == want {
			return true
		}
	}
	return false
}

func parseCLIVersionPorts(raw string) ([]PortBinding, string) {
	if raw == "" {
		return nil, ""
	}
	var out []PortBinding
	tuxee := ""
	for _, entry := range strings.Split(raw, ",") {
		left, right, ok := strings.Cut(strings.TrimSpace(entry), "->")
		if !ok {
			continue
		}
		privStr, proto, _ := strings.Cut(right, "/")
		priv, _ := strconv.Atoi(privStr)
		hostIP, pubStr, _ := strings.Cut(left, ":")
		pub, _ := strconv.Atoi(pubStr)
		out = append(out, PortBinding{PrivatePort: priv, PublicPort: pub, Protocol: proto, HostIP: hostIP})
		if priv == 1337 && pub > 0 {
			tuxee = fmt.Sprintf("http://127.0.0.1:%d", pub)
		}
	}
	return out, tuxee
}

func parseSizePair(raw string) (uint64, uint64) {
	a, b, ok := strings.Cut(raw, "/")
	if !ok {
		return 0, 0
	}
	return parseHumanBytes(strings.TrimSpace(a)), parseHumanBytes(strings.TrimSpace(b))
}

func parseHumanBytes(s string) uint64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	idx := 0
	for idx < len(s) && ((s[idx] >= '0' && s[idx] <= '9') || s[idx] == '.') {
		idx++
	}
	val, err := strconv.ParseFloat(s[:idx], 64)
	if err != nil {
		return 0
	}
	unit := strings.ToUpper(strings.TrimSpace(s[idx:]))
	mult := 1.0
	switch unit {
	case "KB", "KIB", "K":
		mult = 1024
	case "MB", "MIB", "M":
		mult = 1024 * 1024
	case "GB", "GIB", "G":
		mult = 1024 * 1024 * 1024
	}
	return uint64(val * mult)
}
