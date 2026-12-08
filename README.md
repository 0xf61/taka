# Taka

**Taka** is a lightweight container deck, Go CLI, and embedded WebUI for security research and ephemeral development environments — built for speed, small image footprints, and zero desktop bloat.

<p align="center">
  <img width="3847" height="1896" alt="Taka WebUI — Desktop &amp; Mobile" src="https://github.com/user-attachments/assets/fab81984-1fef-44ec-b6fd-b37bdc32c416" />
</p>

## Why Taka? (Taka vs. Alternatives)

Most containerized pentest suites and browser-VDI stacks (such as Kasm-based desktops or monolithic 30+ GB frameworks) ship full X11/XFCE/VNC layers, duplicate toolchains, and gigabytes of desktop overhead you rarely use. Taka strips that away:

| Feature | Taka (`pwnbox` / `kali` / `arch` / `alpine`) | Heavyweight Alternatives (Kasm, VDI & monolithic suites) |
| :--- | :--- | :--- |
| **Full `pwnbox` image size** | **~10.1 GB** on disk (smaller `kali`/`arch`/`alpine` presets) | **15–35+ GB** on disk (VDI / full monolithic suites) |
| **Web UI & Terminal** | Single static Go binary (`taka ui`) + [Tuxee](https://github.com/agent0ai/tuxee) (no full Xorg/XFCE desktop) | Heavy Xorg / XFCE / KasmVNC / browser streaming layers |
| **Session Recording** | Automatic `asciinema` + `tmux` recording in WebUI & `taka sh` | Manual setup or no built-in cast capture |
| **Container Backup / Export** | Smart overlayfs diff export (`<name>-<date>.tar.gz`, excludes `.cache`) | Full multi-GB image/volume dumps |
| **Multi-Host & Tunnels** | Built-in Docker context switcher & live port forwarding in WebUI | Separate SSH/Docker wrapper scripts |
| **Architectures** | Native `linux/amd64` & `linux/arm64` weekly builds | Often amd64-first or heavy emulation |

## Install

### Prebuilt binary (macOS Apple Silicon & Linux amd64 / arm64)

Download the latest binary from [GitHub Releases](https://github.com/0xf61/taka/releases/latest):

```sh
# Example: macOS Apple Silicon (darwin/arm64)
curl -fsSL https://github.com/0xf61/taka/releases/latest/download/taka-darwin-arm64 -o /usr/local/bin/taka
chmod +x /usr/local/bin/taka
```

### From source (Go)

```sh
go install github.com/0xf61/taka@latest
```

### Self-update

```sh
taka update --check
taka update
```

## Quick Start

### Launch the WebUI

```sh
taka ui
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

## Presets

| Preset | Image | Notes |
| :--- | :--- | :--- |
| `pwnbox` | `ghcr.io/0xf61/taka:pwnbox` | Kali-based security research box with Tuxee on `:1337`, `tmux`, `asciinema`, `fish`, `netexec`, `impacket`, `bloodyad`, `certipy-ad`, `coercer`, `kerbrute`, `nuclei`, `sqlmap`, `metasploit`, `chisel`, `ligolo-ng`, `gh`, `iz`, and recon tools (`assetfinder`, `waybackurls`, `gau`, `httprobe`, `gf`, `meg`, `qsreplace`). |
| `kali` | `ghcr.io/0xf61/taka:kali` | Lean Kali rolling container with `fish`, `tmux`, `asciinema`, `lazygit`, and `netbird`. |
| `arch` | `ghcr.io/0xf61/taka:arch` | Arch Linux dev container with `fish`, `tmux`, `asciinema`, Go, Rust, and Node. |
| `alpine` | `ghcr.io/0xf61/taka:alpine` | Minimal Alpine container with `fish`, `tmux`, `asciinema`, Neovim (LazyVim), Go, Rust, and Node. |

### Direct Docker usage

```sh
docker run -d --name pwnbox --hostname pwnbox \
  --cap-add NET_ADMIN \
  --device /dev/net/tun:/dev/net/tun \
  -p 1337:1337 \
  ghcr.io/0xf61/taka:pwnbox
```

Tuxee listens on port `1337` (credentials: `pwnbox` / `pwnbox`).
