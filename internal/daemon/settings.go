package daemon

import (
	"errors"
	"net/netip"
	"time"

	"github.com/napisani/muxsy/internal/hook"
)

// PollIntervalSetting is how often the daemon looks for changes the
// multiplexer's change notices do not report.
var PollIntervalSetting = hook.NewSetting("poll_interval", func(interval seconds) (time.Duration, error) {
	return time.Duration(float64(interval) * float64(time.Second)), nil
})

// seconds is poll_interval as init.lua writes it.
type seconds float64

func (s *seconds) Validate() error {
	if *s < 1 || *s > 3600 {
		return errors.New("must be a number of seconds from 1 to 3600")
	}
	return nil
}

// ListenSetting is the network listener's address on every host whose own
// hosts entry names none. The daemon reads it once, when it starts.
var ListenSetting = hook.NewSetting("listen", func(address address) (string, error) {
	return string(address), nil
})

// address is an IP and port, such as "100.64.0.7:7323": a name would make
// what the daemon binds depend on resolution.
type address string

func (a *address) Validate() error {
	_, err := netip.ParseAddrPort(string(*a))
	return err
}
