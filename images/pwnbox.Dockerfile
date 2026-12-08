# ---- Stage 1: toolchain builder ----
# go/rust/gcc/uv only exist here; the final image never sees them (~800MB saved).
# NetExec's aardwolf dep needs cargo, pdtm refuses binaries outside $HOME (run as pwnbox).
FROM kalilinux/kali-bleeding-edge AS tools

# Pin the Kali CDN mirror: http.kali.org redirects to geo mirrors that
# intermittently return HTTP 500 on CI runners and break the build.
# Plain HTTP is fine for apt (release files are GPG-signed); the base image
# ships without ca-certificates, so https would fail certificate verification.
RUN printf '%s\n' \
    'Types: deb' \
    'URIs: http://kali.download/kali/' \
    'Suites: kali-rolling kali-bleeding-edge' \
    'Components: main contrib non-free non-free-firmware' \
    'Signed-By: /usr/share/keyrings/kali-archive-keyring.gpg' \
    > /etc/apt/sources.list.d/kali.sources

ENV DEBIAN_FRONTEND=noninteractive
ENV TZ=UTC

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
    ca-certificates cargo curl gcc git golang python3 python3-dev && \
    curl -LsSf https://astral.sh/uv/install.sh | env UV_INSTALL_DIR=/usr/local/bin sh && \
    useradd -m pwnbox

RUN set -e; \
    pids=""; \
    for pkg in \
      github.com/bitquark/shortscan/cmd/shortscan@v0.9.2 \
      github.com/ropnop/kerbrute@latest \
      github.com/tomnomnom/waybackurls@latest \
      github.com/tomnomnom/httprobe@latest \
      github.com/tomnomnom/assetfinder@latest \
      github.com/tomnomnom/meg@latest \
      github.com/tomnomnom/qsreplace@latest \
      github.com/tomnomnom/gf@latest \
      github.com/lc/gau/v2/cmd/gau@latest \
      github.com/rix4uni/unew@latest \
      github.com/gcla/termshark/v2/cmd/termshark@latest; do \
      go install "$pkg" & \
      pids="$pids $!"; \
    done; \
    for pid in $pids; do wait "$pid"; done; \
    go clean -modcache

USER pwnbox
ENV UV_TOOL_DIR=/home/pwnbox/.local/uv-tools \
    UV_TOOL_BIN_DIR=/home/pwnbox/.local/bin
RUN go run github.com/projectdiscovery/pdtm/cmd/pdtm@latest \
    -i nuclei,subfinder,httpx \
    -bp /home/pwnbox/.local/bin -nc -duc && \
    uv tool install --force "git+https://github.com/Pennyw0rth/NetExec.git@main" && \
    # first nxc run inits ~/.nxc and exits 1
    /home/pwnbox/.local/bin/nxc --version || true && \
    uv tool install frida-tools && \
    uv tool install impacket && \
    go clean -modcache && rm -rf /home/pwnbox/.cache

# ---- Stage 2: Tuxee web UI (replaces the old xrdp + XFCE desktop) ----
# Binary, GUI (tuxee-Xvnc/vncpasswd) and docker runtime scripts are harvested
# from the official image; the libs they need are installed with the tooling
# layer below.
FROM agent0ai/tuxee:latest AS tuxee

FROM kalilinux/kali-bleeding-edge

# Pin the Kali CDN mirror: http.kali.org redirects to geo mirrors that
# intermittently return HTTP 500 on CI runners and break the build.
# Plain HTTP is fine for apt (release files are GPG-signed); the base image
# ships without ca-certificates, so https would fail certificate verification.
RUN printf '%s\n' \
    'Types: deb' \
    'URIs: http://kali.download/kali/' \
    'Suites: kali-rolling kali-bleeding-edge' \
    'Components: main contrib non-free non-free-firmware' \
    'Signed-By: /usr/share/keyrings/kali-archive-keyring.gpg' \
    > /etc/apt/sources.list.d/kali.sources

LABEL maintainer="github.com/0xf61"
LABEL org.opencontainers.image.source="https://github.com/0xf61/taka"
LABEL org.opencontainers.image.description="Pentest container with VPN, web terminal UI and security tooling"

ENV DEBIAN_FRONTEND=noninteractive
ENV TZ=UTC

# Base. GUI comes from Tuxee (web terminals), so no xrdp/XFCE/Xorg packages
# are installed at all (~1 GB lighter than RDP+XFCE).
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
    kali-linux-core && \
    apt-get clean && rm -rf /var/lib/apt/lists/*

# Security tooling + dev/CLI. No compilers or -dev headers: everything that
# needed them was built in the tools stage.
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
    adb \
    apktool \
    aria2 \
    bettercap \
    bloodyad \
    btop \
    caido \
    certipy-ad \
    chisel \
    coercer \
    curl \
    dbus \
    default-jre \
    enum4linux-ng \
    evil-winrm \
    fastfetch \
    fd-find \
    feroxbuster \
    ffuf \
    fish \
    fonts-dejavu-core \
    fzf \
    git \
    gzip \
    hashcat \
    iproute2 \
    iptables \
    iputils-ping \
    jq \
    lazygit \
    ligolo-ng \
    lsd \
    libjpeg62-turbo \
    libnettle8t64 \
    libpam-modules \
    libpam-runtime \
    libpam0g \
    libpixman-1-0 \
    libstdc++6 \
    libunwind8 \
    libxfont2 \
    matchbox-window-manager \
    metasploit-framework \
    microsocks \
    mitm6 \
    net-tools \
    nmap \
    openconnect \
    openresolv \
    openvpn \
    proxychains4 \
    python3 \
    python3-argcomplete \
    radare2 \
    responder \
    ripgrep \
    rlwrap \
    smbclient \
    sqlmap \
    sudo \
    tmux \
    asciinema \
    tini \
    tshark \
    x11-xkb-utils \
    xkb-data \
    xterm \
    unzip \
    wget \
    wireguard \
    wpscan \
    zip && \
    # python3-impacket ships wrappers pointing into /usr/share/doc (which we
    # delete); remove the broken wrappers, upstream impacket is uv-installed
    rm -f /usr/bin/impacket-* && \
    apt-get clean && rm -rf /var/lib/apt/lists/* /tmp/* /var/log/* \
        /usr/share/doc /usr/share/man /usr/share/locale/* /usr/share/info

RUN mkdir -p /etc/apt/keyrings && \
    curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg \
        -o /etc/apt/keyrings/githubcli-archive-keyring.gpg && \
    echo "deb [arch=amd64,arm64 signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" \
        > /etc/apt/sources.list.d/github-cli.list && \
    apt-get update && \
    apt-get install -y --no-install-recommends gh && \
    rm -rf /var/cache/apt /var/lib/apt/lists/*

# Netbird (its install.sh runs its own apt-get update, so clean lists after)
RUN curl -fsSL https://pkgs.netbird.io/install.sh | sh && \
    apt-get clean && rm -rf /var/lib/apt/lists/*

RUN useradd -m -s /usr/bin/fish -G sudo pwnbox && \
    echo "pwnbox:pwnbox" | chpasswd && \
    echo "pwnbox ALL=(ALL) NOPASSWD: ALL" >> /etc/sudoers

RUN git clone --depth 1 https://github.com/1ndianl33t/Gf-Patterns /tmp/gfpatterns && \
    mkdir -p /home/pwnbox/.gf /root/.gf && \
    find /tmp/gfpatterns -maxdepth 1 -name '*.json' -exec cp {} /home/pwnbox/.gf/ \; -exec cp {} /root/.gf/ \; && \
    rm -rf /tmp/gfpatterns && \
    chown -R pwnbox:pwnbox /home/pwnbox/.gf

RUN git clone --filter=blob:none --no-checkout --depth 1 https://github.com/danielmiessler/SecLists /usr/share/seclists && \
    git -C /usr/share/seclists sparse-checkout set --no-cone \
      /Discovery/Web-Content/common.txt \
      /Discovery/Web-Content/raft-medium-directories.txt \
      /Discovery/Web-Content/raft-medium-files.txt \
      /Discovery/DNS/subdomains-top1million-5000.txt \
      /Discovery/DNS/subdomains-top1million-20000.txt \
      /Fuzzing/LFI/ \
      /Fuzzing/SQLi/ \
      /Fuzzing/XSS/ \
      /Usernames/top-usernames-shortlist.txt && \
    git -C /usr/share/seclists checkout && \
    rm -rf /usr/share/seclists/.git

# Go binaries + uv venvs (venv python paths match: same base, same python3).
# Must come after useradd or --chown=pwnbox can't resolve and .local ends up root-owned.
COPY --from=tools /root/go/bin/shortscan /usr/local/bin/shortscan
COPY --from=tools /root/go/bin/kerbrute /usr/local/bin/kerbrute
COPY --from=tools /root/go/bin/waybackurls /usr/local/bin/waybackurls
COPY --from=tools /root/go/bin/httprobe /usr/local/bin/httprobe
COPY --from=tools /root/go/bin/assetfinder /usr/local/bin/assetfinder
COPY --from=tools /root/go/bin/meg /usr/local/bin/meg
COPY --from=tools /root/go/bin/qsreplace /usr/local/bin/qsreplace
COPY --from=tools /root/go/bin/gf /usr/local/bin/gf
COPY --from=tools /root/go/bin/gau /usr/local/bin/gau
COPY --from=tools /root/go/bin/unew /usr/local/bin/unew
COPY --from=tools /root/go/bin/termshark /usr/local/bin/termshark
COPY --from=tools --chown=pwnbox:pwnbox /home/pwnbox/.local /home/pwnbox/.local

# Prebuilt release binary so main.version is embedded via ldflags (CalVer tags
# like v2026.12.03 are not valid Go SemVer, so `go install @latest` falls back
# to a v0.0.0-... pseudo-version).
ARG TARGETARCH
RUN curl -fsSL -o /tmp/iz "https://github.com/0xf61/iz/releases/latest/download/iz-linux-${TARGETARCH}" && \
    curl -fsSL -o /tmp/iz.sha256 "https://github.com/0xf61/iz/releases/latest/download/checksums.txt" && \
    (cd /tmp && grep "  iz-linux-${TARGETARCH}\$" iz.sha256 | sed "s/iz-linux-${TARGETARCH}/iz/" | sha256sum -c -) && \
    install -m 0755 /tmp/iz /usr/local/bin/iz && \
    rm -f /tmp/iz /tmp/iz.sha256

# Editor: red on amd64 (single binary, ~72 MB); neovim on arm64 until Linux ARM64 binary ships.
RUN if [ "$TARGETARCH" = "amd64" ]; then \
      curl -fsSL https://getred.dev/install.sh | RED_INSTALL_DIR=/usr/local/bin sh && \
      red --self-check; \
    else \
      apt-get update && \
      apt-get install -y --no-install-recommends neovim && \
      apt-get clean && rm -rf /var/lib/apt/lists/*; \
    fi

RUN echo "fish_add_path -g /home/pwnbox/.local/bin" >> /etc/fish/config.fish
ENV PATH="/home/pwnbox/.local/bin:${PATH}"

# Fish tab-completion for nxc. Bakes argcomplete's wrapper into the pwnbox
# user's config; at completion time it invokes nxc itself, no runtime deps.
RUN mkdir -p /home/pwnbox/.config/fish && \
    register-python-argcomplete -s fish nxc >> /home/pwnbox/.config/fish/config.fish && \
    chown -R pwnbox:pwnbox /home/pwnbox/.config

COPY tmux.conf /etc/tmux.conf

# ---- Tuxee runtime (persistent web terminals + file manager) ----
# Go binary + per-terminal Xvnc binaries from the official image; the apt
# libs they need are already in the tooling layer above. Config is ours:
# plain HTTP on 1337, HTTPS disabled, PAM login (root/pwnbox).
# tuxee-pacat/pulseaudio are skipped: audio forwarding needs tuxee's separate
# audio stage; terminals and files are unaffected.
COPY pwnbox/tuxee.json /etc/tuxee/config.json
COPY --from=tuxee /usr/local/lib/tuxee /usr/local/lib/tuxee
COPY --from=tuxee /usr/local/bin/tuxee-Xvnc /usr/local/bin/tuxee-Xvnc
COPY --from=tuxee /usr/local/bin/tuxee-vncpasswd /usr/local/bin/tuxee-vncpasswd
COPY --from=tuxee /init /init
COPY --chmod=0755 --from=tuxee /opt/tuxee/entrypoint.sh /opt/tuxee/entrypoint.sh
COPY --chmod=0755 --from=tuxee /opt/tuxee/docker-init.sh /opt/tuxee/docker-init.sh

RUN ln -sf /usr/local/lib/tuxee/tuxee /usr/local/bin/tuxee && \
    mkdir -p /var/lib/tuxee && chmod 0700 /var/lib/tuxee

EXPOSE 1337
VOLUME ["/var/lib/tuxee"]
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=30s --timeout=5s CMD ["/usr/local/bin/tuxee", "healthcheck", "--config", "/etc/tuxee/config.json"]
ENTRYPOINT ["/usr/bin/tini", "--", "/opt/tuxee/entrypoint.sh", "/init"]
CMD ["/usr/local/bin/tuxee", "serve", "--config", "/etc/tuxee/config.json"]
