# Another host for muxsy's end-to-end tests: sshd, tmux, git and mosh, and a
# user to log in as. Each container gets muxsy and the test's key copied in
# when it starts, so this image changes only with this file.
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends openssh-server tmux git mosh locales procps ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && sed -i 's/^# *en_US.UTF-8/en_US.UTF-8/' /etc/locale.gen && locale-gen \
 && useradd --create-home --shell /bin/bash muxsy \
 && mkdir -p /run/sshd /home/muxsy/.ssh \
 && chown muxsy:muxsy /home/muxsy/.ssh && chmod 700 /home/muxsy/.ssh \
 && ssh-keygen -A
ENV LANG=en_US.UTF-8
# The key is copied in as root; muxsy's own checks are the test's subject.
RUN printf 'PasswordAuthentication no\nStrictModes no\nAcceptEnv LANG LC_*\n' > /etc/ssh/sshd_config.d/e2e.conf \
 && echo 'LANG=en_US.UTF-8' > /etc/default/locale
# The daemon and SSH sessions must select the same container-local socket.
RUN printf '%s\n' '#!/bin/sh' 'unset TMUX TMUX_PANE' 'exec /usr/bin/tmux -L default "$@"' \
      > /usr/local/bin/tmux \
 && chmod 755 /usr/local/bin/tmux
EXPOSE 22
CMD ["/usr/sbin/sshd", "-D", "-e"]
