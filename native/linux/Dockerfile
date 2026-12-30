# Builds the Linux app from another system. Wails needs GTK 4.10, and Ubuntu
# 24.04 is an old C library with it, so the result runs on newer systems too.
FROM golang:1.26-trixie AS go

FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates gcc git libgtk-4-dev libwebkitgtk-6.0-dev make pkg-config \
    && rm -rf /var/lib/apt/lists/*
COPY --from=go /usr/local/go /usr/local/go
ENV GOPATH=/go PATH=/usr/local/go/bin:$PATH
