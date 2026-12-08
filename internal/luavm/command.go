package luavm

import (
	"context"
	"errors"
	"fmt"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/host"
)

// RunCommand is a Lua function name(host, argv, options) running argv, with
// no shell, on the host runners names, within options.timeout seconds and
// ctx. It returns a table with code, stdout and stderr for a command that
// ran, whatever its exit status, and nil, message, kind for one that did not
// ("timeout", "unreachable" or "error").
func RunCommand(ctx context.Context, l *lua.LState, name string, runners func(host.Name) (command.Runner, error)) int {
	hostName := l.CheckString(1)
	words := l.CheckTable(2)
	var argv []string
	for index := 1; index <= words.Len(); index++ {
		word, ok := words.RawGetInt(index).(lua.LString)
		if !ok {
			l.RaiseError("%s: argv[%d] must be a string", name, index)
		}
		argv = append(argv, string(word))
	}
	if len(argv) == 0 {
		l.RaiseError("%s: argv is empty", name)
	}
	timeout := command.DefaultTimeout
	if options := l.OptTable(3, nil); options != nil {
		switch seconds := options.RawGetString("timeout").(type) {
		case *lua.LNilType:
		case lua.LNumber:
			if seconds <= 0 {
				l.RaiseError("%s: timeout must be a positive number of seconds", name)
			}
			timeout = time.Duration(float64(seconds) * float64(time.Second))
		default:
			l.RaiseError("%s: timeout must be a positive number of seconds", name)
		}
	}
	failed := func(kind string, err error) int {
		l.Push(lua.LNil)
		l.Push(lua.LString(err.Error()))
		l.Push(lua.LString(kind))
		return 3
	}
	runner, err := runners(host.Name(hostName))
	if err != nil {
		return failed("error", err)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	output, err := runner.Run(ctx, argv[0], argv[1:]...)
	code, stderr := 0, ""
	if err != nil {
		var exit *command.ExitError
		switch {
		case errors.Is(err, command.ErrUnreachable):
			return failed("unreachable", err)
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return failed("timeout", fmt.Errorf("timed out after %s", timeout))
		case errors.As(err, &exit):
			code, stderr = exit.Code, exit.Stderr
		default:
			return failed("error", err)
		}
	}
	result := l.NewTable()
	result.RawSetString("code", lua.LNumber(code))
	result.RawSetString("stdout", lua.LString(output))
	result.RawSetString("stderr", lua.LString(stderr))
	l.Push(result)
	return 1
}
