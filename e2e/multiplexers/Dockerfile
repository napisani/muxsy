# The tests that run across multiplexers: Go, git, Node for the Pi fake, and
# every multiplexer muxsy drives on Linux, so none need be installed where the
# tests are started. The source is mounted when a container runs, so this
# image changes only with this file.
FROM ubuntu:24.04
ARG TARGETARCH
ARG GO_VERSION=1.26.12
ARG ZELLIJ_VERSION=0.46.1
ARG WEZTERM_VERSION=20240203-110809-5046fc22
ARG NODE_VERSION=22.24.0
# Ubuntu's tmux 3.4 escapes the control characters muxsy's tmux formats
# separate fields with, so tmux is built from its release.
ARG TMUX_VERSION=3.8a
RUN apt-get update \
 && apt-get install -y --no-install-recommends git procps locales ca-certificates curl xz-utils gcc libc6-dev \
    make bison pkg-config libevent-dev libncurses-dev \
 && sed -i 's/^# *en_US.UTF-8/en_US.UTF-8/' /etc/locale.gen && locale-gen \
 && curl -fsSL "https://github.com/tmux/tmux/releases/download/${TMUX_VERSION}/tmux-${TMUX_VERSION}.tar.gz" | tar -xz -C /tmp \
 && cd "/tmp/tmux-${TMUX_VERSION}" && ./configure --prefix=/usr/local >/dev/null && make -j"$(nproc)" >/dev/null && make install >/dev/null \
 && cd / && rm -rf "/tmp/tmux-${TMUX_VERSION}" /var/lib/apt/lists/*
ENV LANG=en_US.UTF-8
RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${TARGETARCH}.tar.gz" | tar -xz -C /usr/local
RUN arch=$([ "$TARGETARCH" = arm64 ] && echo aarch64 || echo x86_64) \
 && curl -fsSL "https://github.com/zellij-org/zellij/releases/download/v${ZELLIJ_VERSION}/zellij-no-web-${arch}-unknown-linux-musl.tar.gz" \
    | tar -xz -C /usr/local/bin zellij
RUN curl -fsSLo /tmp/wezterm.deb "https://github.com/wezterm/wezterm/releases/download/${WEZTERM_VERSION}/wezterm-${WEZTERM_VERSION}.Ubuntu22.04.${TARGETARCH}.deb" \
 && apt-get update && apt-get install -y --no-install-recommends /tmp/wezterm.deb \
 && rm -rf /tmp/wezterm.deb /var/lib/apt/lists/*
RUN arch=$([ "$TARGETARCH" = arm64 ] && echo arm64 || echo x64) \
 && curl -fsSL "https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-${arch}.tar.xz" \
    | tar -xJ -C /usr/local --strip-components=1 --exclude='*/include' --exclude='*/share'
# Tests run as a user, as muxsy does, and never as root.
RUN userdel --remove ubuntu && useradd --create-home --uid 1000 --shell /bin/bash muxsy \
 && mkdir -p /home/muxsy/go /home/muxsy/.cache && chown -R muxsy:muxsy /home/muxsy
USER muxsy
ENV PATH=/usr/local/go/bin:/home/muxsy/go/bin:$PATH GOPATH=/home/muxsy/go GOFLAGS=-buildvcs=false GOTOOLCHAIN=local
