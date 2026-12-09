package docker

// TransportKind describes how taka talks to a Docker endpoint.
type TransportKind string

const (
	TransportUnix TransportKind = "unix"
	TransportCLI  TransportKind = "cli"
)

// Context represents a discovered Docker context.
type Context struct {
	Name        string        `json:"name"`
	Host        string        `json:"host"`
	Description string        `json:"description,omitempty"`
	Transport   TransportKind `json:"transport"`
	Active      bool          `json:"active"`
}

// PortBinding describes a container-to-host port mapping.
type PortBinding struct {
	PrivatePort int    `json:"private_port"`
	PublicPort  int    `json:"public_port,omitempty"`
	Protocol    string `json:"protocol"`
	HostIP      string `json:"host_ip,omitempty"`
	URL         string `json:"url,omitempty"`
}

// Mount describes a bind or volume mount.
type Mount struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	ReadOnly    bool   `json:"read_only"`
}

// Container represents a normalized container summary.
type Container struct {
	ID       string        `json:"id"`
	ShortID  string        `json:"short_id"`
	Name     string        `json:"name"`
	Image    string        `json:"image"`
	State    string        `json:"state"`
	Status   string        `json:"status"`
	Ports    []PortBinding `json:"ports"`
	Networks []string      `json:"networks"`
	Created  int64         `json:"created"`
	TuxeeURL string        `json:"tuxee_url,omitempty"`
	Managed  bool          `json:"managed"`
}

// ContainerDetail extends Container with inspect metadata.
type ContainerDetail struct {
	Container
	Cmd        []string          `json:"cmd"`
	Entrypoint []string          `json:"entrypoint"`
	Env        []string          `json:"env"`
	Mounts     []Mount           `json:"mounts"`
	Labels     map[string]string `json:"labels"`
	IPs        map[string]string `json:"ips"`
	TTY        bool              `json:"tty"`
}

// Stats represents a point-in-time container resource snapshot.
type Stats struct {
	CPUPercent float64 `json:"cpu_percent"`
	MemUsed    uint64  `json:"mem_used"`
	MemLimit   uint64  `json:"mem_limit"`
	MemPercent float64 `json:"mem_percent"`
	NetRxBytes uint64  `json:"net_rx_bytes"`
	NetTxBytes uint64  `json:"net_tx_bytes"`
	PIDs       uint64  `json:"pids"`
}

// Network represents a normalized Docker network.
type Network struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Driver     string            `json:"driver"`
	Scope      string            `json:"scope"`
	Subnet     string            `json:"subnet,omitempty"`
	Internal   bool              `json:"internal"`
	Containers map[string]string `json:"containers"`
}

// Image represents a normalized local Docker image.
type Image struct {
	ID          string   `json:"id"`
	Tags        []string `json:"tags"`
	RepoDigests []string `json:"repo_digests,omitempty"`
	Size        int64    `json:"size"`
	Created     int64    `json:"created"`
	Preset      string   `json:"preset,omitempty"`
}

// Event represents a normalized Docker daemon event.
type Event struct {
	Type   string `json:"type"`
	Action string `json:"action"`
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Time   int64  `json:"time"`
}

// RunSpec defines options for launching a new taka vessel.
type RunSpec struct {
	Preset    string            `json:"preset,omitempty"`
	Image     string            `json:"image,omitempty"`
	Name      string            `json:"name,omitempty"`
	Network   string            `json:"network,omitempty"`
	Workdir   string            `json:"workdir,omitempty"`
	Wordlists map[string]string `json:"wordlists,omitempty"` // hostPath -> containerPath
	Env       []string          `json:"env,omitempty"`       // host env var names to pass through
	Port      int               `json:"port,omitempty"`
	BindHost  string            `json:"bind_host,omitempty"`
	VPN       bool              `json:"vpn"`
	Detach    bool              `json:"detach"`
	Remove    bool              `json:"remove"`
}
