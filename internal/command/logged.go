package command

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"time"
)

const (
	maxLoggedCommandBytes = 300
	maxLoggedStderrBytes  = 500
)

type logged struct {
	inner  Runner
	logger *slog.Logger
	host   string
}

// Logged records every command inner runs at debug level, tagged with host.
//
// CONTRACT: a decorator of Runner, which its callers hold.
func Logged(inner Runner, logger *slog.Logger, host string) Runner {
	return logged{inner: inner, logger: logger, host: host}
}

func (l logged) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return l.log(ctx, -1, name, args, func() ([]byte, error) { return l.inner.Run(ctx, name, args...) })
}

func (l logged) RunBounded(ctx context.Context, limit int, name string, args ...string) ([]byte, error) {
	return l.log(ctx, -1, name, args, func() ([]byte, error) { return RunBounded(ctx, l.inner, limit, name, args...) })
}

// RunInput logs the size of input, never its content.
func (l logged) RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	return l.log(ctx, len(input), name, args, func() ([]byte, error) { return RunInput(ctx, l.inner, input, name, args...) })
}

// Converse logs the command as it starts; what it says is not logged.
func (l logged) Converse(ctx context.Context, line func([]byte), name string, args ...string) (io.WriteCloser, <-chan error, error) {
	l.logger.LogAttrs(ctx, slog.LevelDebug, "command.converse", slog.String("host", l.host), slog.String("cmd", truncate(Line(name, args...), maxLoggedCommandBytes)))
	return Converse(ctx, l.inner, line, name, args...)
}

func (l logged) log(ctx context.Context, inputBytes int, name string, args []string, run func() ([]byte, error)) ([]byte, error) {
	if !l.logger.Enabled(ctx, slog.LevelDebug) {
		return run()
	}
	started := time.Now()
	output, err := run()
	attrs := []slog.Attr{
		slog.String("host", l.host),
		slog.String("cmd", truncate(Line(name, args...), maxLoggedCommandBytes)),
		slog.Int64("ms", time.Since(started).Milliseconds()),
	}
	if inputBytes >= 0 {
		attrs = append(attrs, slog.Int("stdin_bytes", inputBytes))
	}
	if err != nil {
		code, _ := ExitCode(err)
		attrs = append(attrs, slog.Int("exit", code), slog.String("err", truncate(err.Error(), maxLoggedStderrBytes)))
	} else {
		attrs = append(attrs, slog.Int("exit", 0))
	}
	l.logger.LogAttrs(ctx, slog.LevelDebug, "command", attrs...)
	return output, err
}

func truncate(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}
