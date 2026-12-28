// Command dev-proxy is the browser ingress for the local development server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
)

func main() {
	if len(os.Args) != 4 {
		// PANICS: Invalid launcher arguments prevent the proxy from starting.
		log.Fatal("usage: dev-proxy host port frontend-socket")
	}
	if err := serve(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		// PANICS: A startup or listener failure must reach the launcher.
		log.Fatal(err)
	}
}

func serve(host, port, frontendSocket string) error {
	target, err := url.Parse(os.Getenv("MUXSY_DAEMON"))
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
		return errors.New("MUXSY_DAEMON must be an http or https URL")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return fmt.Errorf("bind development proxy: %w", err)
	}
	_, boundPort, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		return fmt.Errorf("read development proxy address: %w", err)
	}

	if _, err := fmt.Fprintln(os.Stdout, boundPort); err != nil {
		return fmt.Errorf("report development proxy port: %w", err)
	}
	if err := os.Stdout.Close(); err != nil {
		return fmt.Errorf("close development proxy readiness pipe: %w", err)
	}

	go func() {
		// EOF also stops the proxy if Bun exits without running cleanup.
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			log.Printf("read launcher pipe: %v", err)
		}
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			log.Printf("close development proxy listener: %v", err)
		}
	}()

	if err := http.Serve(listener, devHandler(host, boundPort, frontendSocket, target)); err != nil && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("serve development proxy: %w", err)
	}
	return nil
}

func devHandler(host, port, frontendSocket string, target *url.URL) http.HandlerFunc {
	authority := net.JoinHostPort(host, port)
	if port == "80" {
		authority = strings.TrimSuffix(authority, ":80")
	}
	frontend := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: "localhost"})
			r.Out.URL.RawQuery = r.In.URL.RawQuery
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", frontendSocket)
			},
			DisableCompression: true,
		},
	}
	daemon := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			r.Out.URL.RawQuery = r.In.URL.RawQuery
		},
		Transport: &http.Transport{DisableCompression: true},
	}

	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Host, authority) && !(port == "80" && strings.EqualFold(r.Host, authority+":80")) {
			http.Error(w, "unexpected Host", http.StatusForbidden)
			return
		}
		path := r.URL.EscapedPath()
		// The daemon sees this proxy as loopback, so never forward peer endpoints.
		if path == "/v1" || strings.HasPrefix(path, "/v1/") {
			if r.Method != http.MethodGet || (path != "/v1/hello" && path != "/v1/noise") {
				http.NotFound(w, r)
				return
			}
			daemon.ServeHTTP(w, r)
			return
		}
		asset := strings.HasPrefix(path, "/_plugins/") || path == "/widget-frame.html"
		if asset && !isUpgrade(r) {
			daemon.ServeHTTP(w, r)
			return
		}
		frontend.ServeHTTP(w, r)
	}
}

func isUpgrade(r *http.Request) bool {
	if r.Header.Get("Upgrade") == "" {
		return false
	}
	for _, value := range r.Header.Values("Connection") {
		for token := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
				return true
			}
		}
	}
	return false
}
