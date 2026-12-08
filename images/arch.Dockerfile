FROM docker.io/archlinux/archlinux:latest

LABEL maintainer="github.com/0xf61"
LABEL org.opencontainers.image.source="https://github.com/0xf61/taka"
LABEL org.opencontainers.image.description="Dev container with security research tools (arch)"

# Base Requirements for working with lazyvim
RUN pacman -Syu --noconfirm \
  asciinema \
  bash \
  curl \
  fd \
  fish \
  fzf \
  git \
  gzip \
  lazygit \
  python3 \
  unzip \
  ripgrep \
  tmux \
  zip

COPY tmux.conf /etc/tmux.conf

# Langs
RUN pacman -S --noconfirm \
  cargo \
  go \
  npm

# Install red on amd64; keep neovim + lazyvim on arm64 until Linux ARM64 binary ships
ARG TARGETARCH
WORKDIR /root
RUN if [ "$TARGETARCH" = "amd64" ]; then \
      curl -fsSL https://getred.dev/install.sh | RED_INSTALL_DIR=/usr/local/bin sh && \
      red --self-check; \
    else \
      pacman -S --noconfirm neovim && \
      git clone https://github.com/LazyVim/starter ~/.config/nvim && \
      rm -rf ~/.config/nvim/.git && \
      nvim --headless "+Lazy! sync" +qa; \
    fi
