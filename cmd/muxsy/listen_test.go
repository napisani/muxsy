package main

import (
	"testing"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
)

// settings are init.lua's decoded settings, by name.
type settings map[string]hook.Value

func (s settings) Setting(name string) (hook.Value, bool) {
	value, ok := s[name]
	return value, ok
}

// One init.lua serves every host: a host listens where its own hosts entry
// says, else where init.lua's listen does, else on loopback.
func TestAHostListensWhereItsOwnEntrySays(t *testing.T) {
	hosts := []host.Config{
		{Name: "mbp", Target: "nick@nicks-macbook-pro.local", Listen: "0.0.0.0:7323"},
		{Name: "supermicro", Target: "nick@supermicro"},
	}
	for _, c := range []struct {
		settings settings
		self     host.Name
		want     string
	}{
		{settings{"hosts": hosts}, "nicks-macbook-pro", "0.0.0.0:7323"},
		{settings{"hosts": hosts}, "supermicro", defaultListen},
		{settings{"hosts": hosts, "listen": "100.64.0.9:7323"}, "supermicro", "100.64.0.9:7323"},
		{settings{"hosts": hosts, "listen": "100.64.0.9:7323"}, "mbp", "0.0.0.0:7323"},
		{settings{}, "mbp", defaultListen},
	} {
		if got := listenAddress(c.settings, c.self); got != c.want {
			t.Errorf("%s with %v: %s, want %s", c.self, c.settings, got, c.want)
		}
	}
}
