# Taka

**Spin up. Hack. Export. Destroy.**

When you are juggling multiple engagements under deadline pressure, it is easy to mix client workspaces, forget to start evidence recording, or tear down a container before backing up your loot. **Taka** automates the ephemeral container lifecycle across local and remote SSH Docker hosts — combining lean security & dev images with a single static Go CLI and embedded WebUI.

- **Automated engagement isolation** — spin up a clean box per engagement, auto-record every shell (`tmux` + `asciinema`), export only the OverlayFS diff (`~/.cache` excluded) into a portable archive, and destroy the container when you are done.
- **Built for local & remote ops** — switch seamlessly across local `unix://` and remote `ssh://` Docker contexts, open instant live TCP & SOCKS5 port forwards without restarting containers, and inject secrets via names-only **Host Env Passthrough**.
- **Two modular products, zero lock-in** — run **Taka Images** (`pwnbox`, `kali`, `arch`, `alpine`) standalone with plain `docker run`, or point **Taka CLI & WebUI (`taka`)** at *any* Docker container or image you already use.
- **Persistent memory for disposable boxes** — `pwnbox` preinstalls companion tool [**`iz`**](https://github.com/0xf61/iz), an AI memory and command execution/output ledger that captures commands, colored outputs, and engagement context so nothing vanishes when a container is destroyed.

<p align="center">
  <img width="3847" height="1896" alt="Taka WebUI — Fleet &amp; Inspector (Desktop &amp; Mobile)" src="https://github.com/user-attachments/assets/fab81984-1fef-44ec-b6fd-b37bdc32c416" />
  <br />
  <sub><em>Fleet dashboard, live resource telemetry, port tunnels, and diff backup — desktop &amp; mobile</em></sub>
</p>

<p align="center">
  <img width="3847" height="1896" alt="Taka WebUI Terminal — asciinema + tmux + iz (Desktop &amp; Mobile)" src="https://github.com/user-attachments/assets/e20304ea-514c-49c4-a200-ac00a2c50711" />
  <br />
  <sub><em>Embedded xterm.js terminal with automatic <code>asciinema</code> recording, persistent <code>tmux</code>, <a href="https://github.com/0xf61/iz"><code>iz</code></a> execution ledger, mobile keybar, and inline port-forwarding drawer</em></sub>
</p>

## The Lifecycle: Spin Up, Hack, Export, Destroy

Under tight engagement deadlines, operational hygiene is usually the first thing to slip. Taka turns isolation, evidence capture, and clean teardown into the default workflow:

| Stage | What Taka Automates |
| :--- | :--- |
| **1. Spin up** | Launch an isolated, VPN-ready (`NET_ADMIN` + `/dev/net/tun`) container on a local or remote `ssh://` Docker host, passing secrets by **env-var name only** so values never leak into shell history, disk, or browser storage. |
| **2. Hack & operate** | Work from CLI (`taka sh`) or the embedded `xterm.js` WebUI (desktop & mobile) over shared `tmux` sessions. Open live TCP and SOCKS5 (`1080`) port forwards on the fly (`⌥P` / `⌃⇧P`) without recreating containers, and hot-wire Docker networks live (`taka net`). |
| **3. Export & preserve** | Every shell records automatically to `asciinema` (`.cast`), while [`iz`](https://github.com/0xf61/iz) in `pwnbox` captures commands, colored outputs, and engagement context in a searchable, syncable ledger. Run `taka export` to snapshot only the OverlayFS diff (`~/.cache` excluded) into a compact `.tar.gz`. |
| **4. Destroy** | Tear the container down with confidence — zero cross-client contamination, full audit trail archived, and instant restore anytime with `taka import`. |

## Two Modular Products — Better Together

Use either piece independently, or pair them for the full workflow:

1. **Taka Images (`pwnbox`, `kali`, `arch`, `alpine`)** — Lean, multi-arch (`linux/amd64`, `linux/arm64`) security and dev containers rebuilt weekly on GHCR. Pull and run them standalone with plain `docker run`, no `taka` binary required.
2. **Taka CLI & WebUI (`taka`)** — A single static `CGO_ENABLED=0` Go binary (`darwin/arm64`, `linux/amd64`, `linux/arm64`) that manages **any** Docker container or image across local and remote SSH Docker contexts — adding browser `tmux` + `asciinema` terminals, live TCP/SOCKS5 port forwarding, OverlayFS diff export/import, live network wiring, and zero-leak Host Env Passthrough.
3. **Companion Memory & Ledger ([`iz`](https://github.com/0xf61/iz))** — Preinstalled in `pwnbox`, `iz` pairs with Taka's disposable containers as a persistent AI memory and command execution/output ledger, preserving commands, full colored terminal output, and engagement notes across container lifecycles.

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
