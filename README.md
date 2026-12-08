# Taka

**Instant pentest & dev containers. One static Go binary. Zero desktop bloat.**

Spin up battle-ready `pwnbox`, `kali`, `arch`, or `alpine` containers locally or over SSH — and drive them from a fast CLI or an embedded browser deck with **live `tmux` + `asciinema` terminals, one-click TCP/SOCKS5 tunnels, OverlayFS diff backups, and zero-leak host env passthrough**.

- **10.1 GB full `pwnbox`, not 35 GB of X11/VDI** — no XFCE, no KasmVNC, no Electron, no browser-streaming lag.
- **One static binary (`taka`)** — CLI + embedded WebUI + vendored `xterm.js`. Drop it in `/usr/local/bin` and go.
- **Seamless laptop ↔ phone sessions** — detach from `taka sh` on your workstation and reattach to the exact same recorded `tmux` session in the mobile WebUI.
- **Built for real engagements** — automatic `asciinema` audit casts + preinstalled [`iz`](https://github.com/0xf61/iz) searchable command ledger (`pwnbox`), VPN (`NET_ADMIN` + `/dev/net/tun`) by default, live Docker network wiring, and secrets passed by env-var *name* only.

<p align="center">
  <img width="3847" height="1896" alt="Taka WebUI — Fleet &amp; Inspector (Desktop &amp; Mobile)" src="https://github.com/user-attachments/assets/fab81984-1fef-44ec-b6fd-b37bdc32c416" />
  <br />
  <sub><em>Fleet dashboard, live resource telemetry, port tunnels, and diff backup — desktop &amp; mobile</em></sub>
</p>

<p align="center">
  <img width="3847" height="1896" alt="Taka WebUI Terminal — asciinema + tmux + iz (Desktop &amp; Mobile)" src="https://github.com/user-attachments/assets/1448dc04-f528-4386-b94c-a48199d9cb8c" />
  <br />
  <sub><em>Embedded xterm.js terminal with automatic <code>asciinema</code> recording, persistent <code>tmux</code>, <a href="https://github.com/0xf61/iz"><code>iz</code></a> execution ledger, mobile keybar, and inline port-forwarding drawer</em></sub>
</p>

## Why Taka? (Taka vs. Alternatives)

Most containerized pentest suites and browser-VDI stacks (Kasm desktops, monolithic 30+ GB frameworks) ship full X11/XFCE/VNC stacks, duplicate toolchains, and gigabytes of desktop overhead you rarely touch. Taka keeps the tools and drops the dead weight:

| Feature | Taka (`pwnbox` / `kali` / `arch` / `alpine`) | Heavyweight Alternatives (Kasm, VDI & monolithic suites) |
| :--- | :--- | :--- |
| **Full `pwnbox` image size** | **~10.1 GB** on disk (even leaner `kali` / `arch` / `alpine` presets) | **15–35+ GB** on disk (VDI / monolithic desktop images) |
| **WebUI & Browser Terminal** | Single static Go binary (`taka ui`) + vendored `xterm.js` (WebSocket PTY + mobile keybar) & [Tuxee](https://github.com/agent0ai/tuxee) | Heavy Xorg / XFCE / KasmVNC / video-streaming browser layers |
| **Session Recording & Audit Trail** | Automatic `asciinema` (`.cast`) + shared `tmux` across CLI/WebUI + [`iz`](https://github.com/0xf61/iz) searchable local/synced execution ledger in `pwnbox` | Manual recording, lost sessions on disconnect, and unsearchable scrollback |
| **Host Env Passthrough** | **Names-only** passthrough via `-e`, `--env-prefix`, and WebUI Settings saved presets — **values never touch the browser or argv** | Plaintext `-e KEY=VAL` in shell history, `.env` files, or web forms |
| **OverlayFS Diff Backup & Import** | Smart `export` / `import` of changed files only (`<name>-<date>.tar.gz`, `~/.cache` excluded by default) | Multi-GB container commits, volume dumps, or manual tarballs |
| **Live Port Forwarding & SOCKS5** | Instant per-container TCP tunnels & SOCKS5 (`1080`) from Inspector or inside the terminal (`⌥P` / `⌃⇧P`) without restarts | Recreating containers with `-p` or juggling manual `ssh -L`/`-D` |
| **Multi-Host Docker Contexts** | Built-in `unix://` & `ssh://` context switcher with live probing and SSE updates | Single-host only or separate wrapper scripts |
| **Live Network Control** | Create, inspect, and hot-wire/unwire Docker networks in WebUI & CLI (`taka net`) | Manual `docker network` commands |
| **CLI / WebUI Binary Targets** | Prebuilt static Go binaries: **`darwin/arm64`**, **`linux/amd64`**, **`linux/arm64`** (plus `go install` for any Go target) | Heavy Docker Compose stacks, Python/Node runtimes, or OS-locked installers |
| **Docker Image Architectures** | Native multi-arch **`linux/amd64`** & **`linux/arm64`** GHCR images rebuilt weekly | Often `amd64`-only or slow QEMU emulation on Apple Silicon / ARM servers |

## Install

### Prebuilt Static Binaries

Prebuilt `CGO_ENABLED=0` binaries (CLI + embedded WebUI) are published on [GitHub Releases](https://github.com/0xf61/taka/releases/latest) for **macOS Apple Silicon** and **Linux (`amd64` / `arm64`)**:

```sh
# macOS Apple Silicon (darwin/arm64)
curl -fsSL https://github.com/0xf61/taka/releases/latest/download/taka-darwin-arm64 -o /usr/local/bin/taka
chmod +x /usr/local/bin/taka

# Linux x86_64 (linux/amd64)
sudo curl -fsSL https://github.com/0xf61/taka/releases/latest/download/taka-linux-amd64 -o /usr/local/bin/taka
sudo chmod +x /usr/local/bin/taka

# Linux ARM64 (linux/arm64)
sudo curl -fsSL https://github.com/0xf61/taka/releases/latest/download/taka-linux-arm64 -o /usr/local/bin/taka
sudo chmod +x /usr/local/bin/taka
```

*(Optional: verify checksums against `SHA256SUMS.txt` from the same release.)*

### From Source (Intel macOS & other platforms)

```sh
go install github.com/0xf61/taka@latest
```

### Self-Update

```sh
taka update --check
taka update
```

## Quick Start

### Launch the WebUI

```sh
taka ui --open
```

The WebUI gives you a live fleet dashboard, container inspector, web terminal (`asciinema` + `tmux`), Docker context switcher, live network management, port forwarding, and one-click diff backup/export.

### CLI Workflow

```sh
# Launch a pwnbox container (creates container taka-mybox) with /workspace mounted and VPN capabilities enabled
taka up pwnbox mybox -d -w .

# Attach an interactive tmux + asciinema-recorded shell
taka sh taka-mybox

# Export container changes (excludes ~/.cache by default -> taka-mybox-YYYYMMDD-HHMMSS.tar.gz)
taka export taka-mybox

# Include caches or export a specific path if needed
taka export taka-mybox --include-cache
taka export taka-mybox --path /home/pwnbox/.taka-casts

# Restore an exported archive into a container
taka import taka-mybox taka-mybox-20261208-120933.tar.gz
```

## Audit Trail (`asciinema` + `iz`)

Every `taka sh` and WebUI session automatically records a full visual replay to `~/.taka-casts/*.cast` via `asciinema`. For structured, searchable evidence, `pwnbox` preinstalls companion tool [**`iz`**](https://github.com/0xf61/iz) — a local-first, syncable command execution ledger:

```sh
# Record a command's metadata and full output in iz's searchable ledger
iz -- nmap -sC -sV 10.10.10.10

# Instantly recall past commands and outputs across engagements
iz recall "10.10.10.10"

# Optional: sync the ledger off ephemeral containers (pass IZ_* via Host Env Passthrough below)
iz sync
```

`asciinema` gives you full-session playback; [`iz`](https://github.com/0xf61/iz) makes every run and output searchable and portable across boxes.

## Host Env Passthrough (Zero Secret Exposure)

Need API tokens, proxy URLs, or `IZ_*` / `GH_TOKEN` / `AWS_*` credentials inside an ephemeral container without leaking values into shell history, `docker inspect` scripts, or browser storage?

Taka passes host environment variables **by name only** (`docker run -e VAR`), inheriting values directly from the host process environment:
- **Values are never sent to the browser** (`/api/settings` exposes sorted variable *names* only).
- **Values are never written to disk** (WebUI stores only the selected variable names in browser `localStorage`).
- **Values never appear in `docker run` CLI arguments**.

### CLI (`-e` and `--env-prefix`)

```sh
# Pass individual host env vars by name (repeatable)
taka up pwnbox engage1 -d -w . -e GH_TOKEN -e HTTP_PROXY

# Pass every host env var matching a prefix (repeatable)
taka up pwnbox engage1 -d -w . --env-prefix IZ_ --env-prefix AWS_

# Combine both
taka up kali recon -d --env-prefix IZ_ -e SHODAN_API_KEY
```

### WebUI (Saved Env Var Selection)

1. Open **Settings → Host Env Passthrough (Names Only)**.
2. Toggle entire prefix groups in one click (e.g. `IZ_*`, `AWS_*` — `IZ_*` is pre-selected by default when present) or search and check individual variable names.
3. Click **`+ New (n)`** to launch a vessel and keep **"Pass host env (N selected in Settings)"** checked.

> [!TIP]
> When running `taka ui` via `systemd` or `launchd`, background services start with a minimal environment. Export the variables you want available via `EnvironmentFile=` (`systemd`) or `EnvironmentVariables` (`launchd`) so they appear in Settings.

## Running `taka ui` as a Daemon & Auth

By default, `taka ui` (alias `taka serve`) binds to `127.0.0.1:7654` with authentication enabled and persists hashed credentials in `~/.config/taka/config.json` (`0600`).

### 1. Configure Credentials First

If you skip this step, `taka ui` auto-generates a one-time password on first boot and prints it to stdout — fine for interactive runs, inconvenient for background daemons. Set your password beforehand:

```sh
# Set interactive WebUI login password (invalidates previous sessions)
taka auth set

# Optional: generate a Bearer token for API / curl automation (shown once)
taka auth token

# Verify auth & config path
taka auth status
```

Useful `taka ui` flags:
- `--bind <addr>` — listen address (default `127.0.0.1:7654`, e.g. `--bind 0.0.0.0:7654` behind TLS/VPN)
- `--open` — launch the WebUI in your default browser on start
- `--no-auth` — disable login (**strictly restricted to loopback `127.0.0.1` / `localhost`**; refused on non-loopback binds)
- `--context <name>` *(global flag before `ui`)* — pin a default Docker context (e.g. `taka --context remote-vps ui`)

> [!WARNING]
> `taka ui` serves plain HTTP. If you bind beyond loopback (`0.0.0.0:7654` or a LAN/VPN IP), always front it with an SSH tunnel (`ssh -L 7654:127.0.0.1:7654 user@host`), NetBird/Tailscale, or a TLS reverse proxy (Caddy/Nginx).

### 2. Linux (`systemd --user`)

Create `~/.config/systemd/user/taka-ui.service`:

```ini
[Unit]
Description=Taka WebUI Deck
After=network-online.target docker.service

[Service]
Type=simple
ExecStart=/usr/local/bin/taka ui --bind 127.0.0.1:7654
# Optional: load host env vars for WebUI Host Env Passthrough
# EnvironmentFile=-%h/.config/taka/env
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
```

Enable and start (with `enable-linger` so it survives SSH logout):

```sh
systemctl --user daemon-reload
systemctl --user enable --now taka-ui.service
loginctl enable-linger "$USER"

# Inspect status & logs
systemctl --user status taka-ui.service
journalctl --user -u taka-ui.service -f
```

### 3. macOS (`launchd`)

Create `~/Library/LaunchAgents/io.0xf61.taka-ui.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>io.0xf61.taka-ui</string>
  <key>ProgramArguments</key>
  <array>
    <string>/usr/local/bin/taka</string>
    <string>ui</string>
    <string>--bind</string>
    <string>127.0.0.1:7654</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin</string>
    <!-- Add any host env vars you want available for WebUI Host Env Passthrough -->
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/tmp/taka-ui.log</string>
  <key>StandardErrorPath</key>
  <string>/tmp/taka-ui.err</string>
</dict>
</plist>
```

Load and manage:

```sh
launchctl bootstrap "gui/$(id -u)" ~/Library/LaunchAgents/io.0xf61.taka-ui.plist
launchctl kickstart -k "gui/$(id -u)/io.0xf61.taka-ui"

# Stop & unload
launchctl bootout "gui/$(id -u)/io.0xf61.taka-ui"
```

## Presets

| Preset | Image | Notes |
| :--- | :--- | :--- |
| `pwnbox` | `ghcr.io/0xf61/taka:pwnbox` | Kali-based security research box with Tuxee on `:1337`, `tmux`, `asciinema`, `fish`, `netexec`, `impacket`, `bloodyad`, `certipy-ad`, `coercer`, `kerbrute`, `nuclei`, `sqlmap`, `metasploit`, `chisel`, `ligolo-ng`, `gh`, [`iz`](https://github.com/0xf61/iz), and recon tools (`assetfinder`, `waybackurls`, `gau`, `httprobe`, `gf`, `meg`, `qsreplace`). |
| `kali` | `ghcr.io/0xf61/taka:kali` | Lean Kali rolling container with `fish`, `tmux`, `asciinema`, `lazygit`, and `netbird`. |
| `arch` | `ghcr.io/0xf61/taka:arch` | Arch Linux dev container with `fish`, `tmux`, `asciinema`, Go, Rust, and Node. |
| `alpine` | `ghcr.io/0xf61/taka:alpine` | Minimal Alpine container with `fish`, `tmux`, `asciinema`, Neovim (LazyVim), Go, Rust, and Node. |

### Direct Docker Usage

```sh
docker run -d --name pwnbox --hostname pwnbox \
  --cap-add NET_ADMIN \
  --device /dev/net/tun:/dev/net/tun \
  -p 1337:1337 \
  ghcr.io/0xf61/taka:pwnbox
```

Tuxee listens on port `1337` (credentials: `pwnbox` / `pwnbox`).
