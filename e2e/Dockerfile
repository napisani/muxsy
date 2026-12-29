# What the end-to-end tests run in: Go, git, Node for the Pi fake, every
# multiplexer muxsy drives on Linux, what Playwright's Chromium links to, and
# ssh, mosh and a Docker client for the tests that link to another host. The
# source is mounted when a container runs, so this image changes only with
# this file.
FROM ubuntu:24.04
ARG TARGETARCH
ARG GO_VERSION=1.26.12
ARG ZELLIJ_VERSION=0.46.1
ARG WEZTERM_VERSION=20240203-110809-5046fc22
ARG NODE_VERSION=22.24.0
# Ubuntu's tmux 3.4 escapes the control characters muxsy's tmux formats
# separate fields with, so tmux is built from its release.
ARG TMUX_VERSION=3.8a
# The Playwright that e2e/go.mod's playwright-go drives.
ARG PLAYWRIGHT_VERSION=1.64.1
ARG BUN_VERSION=1.5.0
# Ubuntu's Git 2.43 cannot compare a pull request as muxsy asks it to.
RUN apt-get update \
 && apt-get install -y --no-install-recommends software-properties-common gpg-agent && add-apt-repository -y ppa:git-core/ppa \
 && apt-get install -y --no-install-recommends git procps locales ca-certificates curl xz-utils gcc libc6-dev \
    make bison pkg-config libevent-dev libncurses-dev openssh-client mosh docker.io docker-buildx \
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
RUN arch=$([ "$TARGETARCH" = arm64 ] && echo aarch64 || echo x64) \
 && curl -fsSLo /tmp/bun.zip "https://github.com/oven-sh/bun/releases/download/bun-v${BUN_VERSION}/bun-linux-${arch}.zip" \
 && python3 -c 'import zipfile; zipfile.ZipFile("/tmp/bun.zip").extractall("/tmp")' \
 && install -m 0755 "/tmp/bun-linux-${arch}/bun" /usr/local/bin/bun && rm -rf /tmp/bun*
RUN npx --yes "playwright@${PLAYWRIGHT_VERSION}" install-deps chromium && rm -rf /root/.npm /var/lib/apt/lists/*
# Tests run as a user, as muxsy does, and never as root.
RUN userdel --remove ubuntu && useradd --create-home --uid 1000 --shell /bin/bash muxsy \
 && mkdir -p /home/muxsy/go /home/muxsy/.cache && chown -R muxsy:muxsy /home/muxsy
USER muxsy
ENV PATH=/usr/local/go/bin:/home/muxsy/go/bin:$PATH GOPATH=/home/muxsy/go GOFLAGS=-buildvcs=false GOTOOLCHAIN=local
