package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type unixClient struct {
	httpClient *http.Client
	streamHTTP *http.Client
}

func newUnixClient(socketPath string) *unixClient {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "unix", socketPath)
	}
	tr1 := &http.Transport{DialContext: dial}
	tr2 := &http.Transport{DialContext: dial}
	return &unixClient{
		httpClient: &http.Client{Transport: tr1, Timeout: 10 * time.Second},
		streamHTTP: &http.Client{Transport: tr2},
	}
}

func (u *unixClient) do(ctx context.Context, method, path string, body any) ([]byte, int, http.Header, error) {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, nil, err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, rdr)
	if err != nil {
		return nil, 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := u.httpClient.Do(req)
	if err != nil {
		return nil, 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, resp.Header, err
	}
	if resp.StatusCode >= 400 {
		return data, resp.StatusCode, resp.Header, fmt.Errorf("docker API %s %s: %s", method, path, parseDockerErr(data, resp.StatusCode))
	}
	return data, resp.StatusCode, resp.Header, nil
}

func parseDockerErr(data []byte, code int) string {
	var msg struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &msg) == nil && msg.Message != "" {
		return msg.Message
	}
	s := strings.TrimSpace(string(data))
	if s != "" {
		return s
	}
	return http.StatusText(code)
}

func (u *unixClient) Ping(ctx context.Context) (string, error) {
	_, _, hdr, err := u.do(ctx, http.MethodGet, "/_ping", nil)
	if err != nil {
		return "", err
	}
	return hdr.Get("Api-Version"), nil
}

func (u *unixClient) ListContainers(ctx context.Context, all bool) ([]Container, error) {
	q := "/containers/json"
	if all {
		q += "?all=1"
	}
	data, _, _, err := u.do(ctx, http.MethodGet, q, nil)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID      string            `json:"Id"`
		Names   []string          `json:"Names"`
		Image   string            `json:"Image"`
		State   string            `json:"State"`
		Status  string            `json:"Status"`
		Created int64             `json:"Created"`
		Labels  map[string]string `json:"Labels"`
		Ports   []struct {
			IP          string `json:"IP"`
			PrivatePort int    `json:"PrivatePort"`
			PublicPort  int    `json:"PublicPort"`
			Type        string `json:"Type"`
		} `json:"Ports"`
		NetworkSettings struct {
			Networks map[string]any `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(raw))
	for _, r := range raw {
		name := ""
		if len(r.Names) > 0 {
			name = strings.TrimPrefix(r.Names[0], "/")
		}
		var ports []PortBinding
		tuxeeURL := ""
		for _, p := range r.Ports {
			ports = append(ports, PortBinding{
				PrivatePort: p.PrivatePort,
				PublicPort:  p.PublicPort,
				Protocol:    p.Type,
				HostIP:      p.IP,
			})
			if p.PrivatePort == 1337 && p.PublicPort > 0 {
				tuxeeURL = fmt.Sprintf("http://127.0.0.1:%d", p.PublicPort)
			}
		}
		var nets []string
		for k := range r.NetworkSettings.Networks {
			nets = append(nets, k)
		}
		sort.Strings(nets)
		out = append(out, Container{
			ID:       r.ID,
			ShortID:  shortID(r.ID),
			Name:     name,
			Image:    r.Image,
			State:    strings.ToLower(r.State),
			Status:   r.Status,
			Ports:    ports,
			Networks: nets,
			Created:  r.Created,
			TuxeeURL: tuxeeURL,
			Managed:  r.Labels["taka.managed"] == "true",
		})
	}
	return out, nil
}

func (u *unixClient) InspectContainer(ctx context.Context, id string) (ContainerDetail, error) {
	if err := ValidateName(id); err != nil {
		return ContainerDetail{}, err
	}
	data, _, _, err := u.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil)
	if err != nil {
		return ContainerDetail{}, err
	}
	var raw struct {
		ID     string `json:"Id"`
		Name   string `json:"Name"`
		State  struct {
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
	if err := json.Unmarshal(data, &raw); err != nil {
		return ContainerDetail{}, err
	}
	ips := make(map[string]string, len(raw.NetworkSettings.Networks))
	var nets []string
	for k, v := range raw.NetworkSettings.Networks {
		nets = append(nets, k)
		ips[k] = v.IPAddress
	}
	sort.Strings(nets)

	var mounts []Mount
	for _, m := range raw.Mounts {
		mounts = append(mounts, Mount{
			Type:        m.Type,
			Source:      m.Source,
			Destination: m.Destination,
			ReadOnly:    !m.RW,
		})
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

func parseInspectPorts(raw map[string][]struct{ HostIP, HostPort string }) ([]PortBinding, string) {
	var out []PortBinding
	tuxee := ""
	for spec, bindings := range raw {
		portStr, proto, _ := strings.Cut(spec, "/")
		var priv int
		_, _ = fmt.Sscanf(portStr, "%d", &priv)
		if len(bindings) == 0 {
			out = append(out, PortBinding{PrivatePort: priv, Protocol: proto})
			continue
		}
		for _, b := range bindings {
			var pub int
			_, _ = fmt.Sscanf(b.HostPort, "%d", &pub)
			out = append(out, PortBinding{
				PrivatePort: priv,
				PublicPort:  pub,
				Protocol:    proto,
				HostIP:      b.HostIP,
			})
			if priv == 1337 && pub > 0 {
				tuxee = fmt.Sprintf("http://127.0.0.1:%d", pub)
			}
		}
	}
	return out, tuxee
}

func (u *unixClient) ContainerStats(ctx context.Context, id string) (Stats, error) {
	if err := ValidateName(id); err != nil {
		return Stats{}, err
	}
	data, _, _, err := u.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/stats?stream=false", nil)
	if err != nil {
		return Stats{}, err
	}
	var raw struct {
		CPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			SystemCPUUsage uint64 `json:"system_cpu_usage"`
			OnlineCPUs     uint64 `json:"online_cpus"`
		} `json:"cpu_stats"`
		PreCPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			SystemCPUUsage uint64 `json:"system_cpu_usage"`
		} `json:"precpu_stats"`
		MemoryStats struct {
			Usage uint64            `json:"usage"`
			Limit uint64            `json:"limit"`
			Stats map[string]uint64 `json:"stats"`
		} `json:"memory_stats"`
		Networks map[string]struct {
			RxBytes uint64 `json:"rx_bytes"`
			TxBytes uint64 `json:"tx_bytes"`
		} `json:"networks"`
		PidsStats struct {
			Current uint64 `json:"current"`
		} `json:"pids_stats"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Stats{}, err
	}
	var cpuDelta, sysDelta float64
	if raw.CPUStats.CPUUsage.TotalUsage > raw.PreCPUStats.CPUUsage.TotalUsage {
		cpuDelta = float64(raw.CPUStats.CPUUsage.TotalUsage - raw.PreCPUStats.CPUUsage.TotalUsage)
	}
	if raw.CPUStats.SystemCPUUsage > raw.PreCPUStats.SystemCPUUsage {
		sysDelta = float64(raw.CPUStats.SystemCPUUsage - raw.PreCPUStats.SystemCPUUsage)
	}
	cpus := float64(raw.CPUStats.OnlineCPUs)
	if cpus == 0 {
		cpus = 1
	}
	cpuPct := 0.0
	if sysDelta > 0 && cpuDelta > 0 {
		cpuPct = (cpuDelta / sysDelta) * cpus * 100.0
	}
	memCache := raw.MemoryStats.Stats["inactive_file"]
	if memCache == 0 {
		memCache = raw.MemoryStats.Stats["cache"]
	}
	memUsed := raw.MemoryStats.Usage
	if memUsed > memCache {
		memUsed -= memCache
	}
	memPct := 0.0
	if raw.MemoryStats.Limit > 0 {
		memPct = float64(memUsed) / float64(raw.MemoryStats.Limit) * 100.0
	}
	var rx, tx uint64
	for _, n := range raw.Networks {
		rx += n.RxBytes
		tx += n.TxBytes
	}
	return Stats{
		CPUPercent: cpuPct,
		MemUsed:    memUsed,
		MemLimit:   raw.MemoryStats.Limit,
		MemPercent: memPct,
		NetRxBytes: rx,
		NetTxBytes: tx,
		PIDs:       raw.PidsStats.Current,
	}, nil
}

func (u *unixClient) ContainerLogs(ctx context.Context, id string, tail int) ([]string, error) {
	if err := ValidateName(id); err != nil {
		return nil, err
	}
	if tail <= 0 {
		tail = 200
	}
	detail, err := u.InspectContainer(ctx, id)
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf("/containers/%s/logs?stdout=1&stderr=1&tail=%d", url.PathEscape(id), tail)
	data, _, _, err := u.do(ctx, http.MethodGet, q, nil)
	if err != nil {
		return nil, err
	}
	var text string
	if detail.TTY {
		text = string(data)
	} else {
		text = stripDockerLogFrames(data)
	}
	lines := strings.Split(strings.TrimRight(text, "\r\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return []string{}, nil
	}
	return lines, nil
}

func stripDockerLogFrames(raw []byte) string {
	var out strings.Builder
	for len(raw) >= 8 {
		// Docker multiplexed stream header: [stream_type(1), 0, 0, 0, size(4 big-endian)]
		if (raw[0] == 1 || raw[0] == 2) && raw[1] == 0 && raw[2] == 0 && raw[3] == 0 {
			sz := int(binary.BigEndian.Uint32(raw[4:8]))
			raw = raw[8:]
			if sz > len(raw) {
				sz = len(raw)
			}
			out.Write(raw[:sz])
			raw = raw[sz:]
			continue
		}
		out.Write(raw)
		break
	}
	if len(raw) > 0 {
		out.Write(raw)
	}
	return out.String()
}

func (u *unixClient) StartContainer(ctx context.Context, id string) error {
	if err := ValidateName(id); err != nil {
		return err
	}
	_, _, _, err := u.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil)
	return err
}

func (u *unixClient) StopContainer(ctx context.Context, id string) error {
	if err := ValidateName(id); err != nil {
		return err
	}
	_, _, _, err := u.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/stop?t=5", nil)
	return err
}

func (u *unixClient) RemoveContainer(ctx context.Context, id string, force bool) error {
	if err := ValidateName(id); err != nil {
		return err
	}
	q := "/containers/" + url.PathEscape(id)
	if force {
		q += "?force=1"
	}
	_, _, _, err := u.do(ctx, http.MethodDelete, q, nil)
	return err
}

func (u *unixClient) ListNetworks(ctx context.Context) ([]Network, error) {
	data, _, _, err := u.do(ctx, http.MethodGet, "/networks", nil)
	if err != nil {
		return nil, err
	}
	return parseNetworksJSON(data)
}

func parseNetworksJSON(data []byte) ([]Network, error) {
	var raw []struct {
		ID       string `json:"Id"`
		Name     string `json:"Name"`
		Driver   string `json:"Driver"`
		Scope    string `json:"Scope"`
		Internal bool   `json:"Internal"`
		IPAM     struct {
			Config []struct {
				Subnet string `json:"Subnet"`
			} `json:"Config"`
		} `json:"IPAM"`
		Containers map[string]struct {
			Name        string `json:"Name"`
			IPv4Address string `json:"IPv4Address"`
		} `json:"Containers"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]Network, 0, len(raw))
	for _, n := range raw {
		subnet := ""
		for _, cfg := range n.IPAM.Config {
			if cfg.Subnet != "" {
				subnet = cfg.Subnet
				break
			}
		}
		conts := make(map[string]string, len(n.Containers))
		for cid, c := range n.Containers {
			conts[shortID(cid)] = strings.TrimSpace(c.Name + " " + c.IPv4Address)
		}
		out = append(out, Network{
			ID:         shortID(n.ID),
			Name:       n.Name,
			Driver:     n.Driver,
			Scope:      n.Scope,
			Subnet:     subnet,
			Internal:   n.Internal,
			Containers: conts,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (u *unixClient) CreateNetwork(ctx context.Context, name, driver, subnet string, internal bool) (Network, error) {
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
	payload := map[string]any{
		"Name":     name,
		"Driver":   driver,
		"Internal": internal,
	}
	if subnet != "" {
		payload["IPAM"] = map[string]any{
			"Config": []map[string]string{{"Subnet": subnet}},
		}
	}
	data, _, _, err := u.do(ctx, http.MethodPost, "/networks/create", payload)
	if err != nil {
		return Network{}, err
	}
	var res struct {
		ID string `json:"Id"`
	}
	_ = json.Unmarshal(data, &res)
	if len(res.ID) > 12 {
		res.ID = res.ID[:12]
	}
	return Network{ID: res.ID, Name: name, Driver: driver, Subnet: subnet, Internal: internal}, nil
}

func (u *unixClient) ConnectNetwork(ctx context.Context, networkID, containerID string) error {
	if err := ValidateName(networkID); err != nil {
		return err
	}
	if err := ValidateName(containerID); err != nil {
		return err
	}
	_, _, _, err := u.do(ctx, http.MethodPost, "/networks/"+url.PathEscape(networkID)+"/connect", map[string]string{
		"Container": containerID,
	})
	return err
}

func (u *unixClient) DisconnectNetwork(ctx context.Context, networkID, containerID string) error {
	if err := ValidateName(networkID); err != nil {
		return err
	}
	if err := ValidateName(containerID); err != nil {
		return err
	}
	_, _, _, err := u.do(ctx, http.MethodPost, "/networks/"+url.PathEscape(networkID)+"/disconnect", map[string]any{
		"Container": containerID,
		"Force":     false,
	})
	return err
}

func (u *unixClient) RemoveNetwork(ctx context.Context, networkID string) error {
	if err := ValidateName(networkID); err != nil {
		return err
	}
	_, _, _, err := u.do(ctx, http.MethodDelete, "/networks/"+url.PathEscape(networkID), nil)
	return err
}

func (u *unixClient) ListImages(ctx context.Context) ([]Image, error) {
	data, _, _, err := u.do(ctx, http.MethodGet, "/images/json", nil)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID          string   `json:"Id"`
		RepoTags    []string `json:"RepoTags"`
		RepoDigests []string `json:"RepoDigests"`
		Size        int64    `json:"Size"`
		Created     int64    `json:"Created"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]Image, 0, len(raw))
	for _, img := range raw {
		preset := ""
		for _, t := range img.RepoTags {
			if p := PresetFromImage(t); p != "" {
				preset = p
				break
			}
		}
		out = append(out, Image{
			ID:          shortID(img.ID),
			Tags:        img.RepoTags,
			RepoDigests: img.RepoDigests,
			Size:        img.Size,
			Created:     img.Created,
			Preset:      preset,
		})
	}
	return out, nil
}

func (u *unixClient) Events(ctx context.Context) (<-chan Event, <-chan error) {
	evCh := make(chan Event, 32)
	errCh := make(chan error, 1)
	go func() {
		defer close(evCh)
		defer close(errCh)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/events", nil)
		if err != nil {
			errCh <- err
			return
		}
		resp, err := u.streamHTTP.Do(req)
		if err != nil {
			errCh <- err
			return
		}
		defer resp.Body.Close()

		sc := bufio.NewScanner(resp.Body)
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
			case evCh <- Event{
				Type:   raw.Type,
				Action: raw.Action,
				ID:     raw.Actor.ID,
				Name:   raw.Actor.Attributes["name"],
				Time:   raw.Time,
			}:
			case <-ctx.Done():
				return
			}
		}
		if err := sc.Err(); err != nil {
			errCh <- err
		}
	}()
	return evCh, errCh
}
