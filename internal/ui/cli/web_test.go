package cli

import (
	"net"
	"reflect"
	"strings"
	"testing"
)

// A link on every address names this computer on the local network by its
// .local name and on the tailnet by its Tailscale name, then loopback, and a
// container bridge's address comes after the network's own; a listener on one
// address is offered there alone.
func TestALinkNamesEachWayToReachTheComputer(t *testing.T) {
	interfaces := []net.IP{
		net.ParseIP("172.17.0.1").To4(), net.ParseIP("192.168.0.162").To4(),
		net.ParseIP("100.121.208.74").To4(), net.ParseIP("127.0.0.1").To4(),
	}
	names := namers{
		local: func(ips []net.IP) string {
			if ips[0].Equal(net.ParseIP("192.168.0.162")) {
				return "mbp.local"
			}
			return ips[0].String()
		},
		tailnet: func(ip net.IP) string {
			if ip.Equal(net.ParseIP("100.121.208.74")) {
				return "mbp.tail1.ts.net"
			}
			return ip.String()
		},
	}
	for _, c := range []struct {
		listen     string
		interfaces []net.IP
		want       []pageHost
	}{
		{"0.0.0.0", interfaces, []pageHost{{"mbp.local", lanPage}, {"mbp.tail1.ts.net", tailnetPage}, {"127.0.0.1", loopbackPage}}},
		// No Tailscale: the local network and loopback.
		{"0.0.0.0", interfaces[:2], []pageHost{{"mbp.local", lanPage}, {"127.0.0.1", loopbackPage}}},
		{"127.0.0.1", interfaces, []pageHost{{"127.0.0.1", loopbackPage}}},
		{"100.121.208.74", interfaces, []pageHost{{"mbp.tail1.ts.net", tailnetPage}}},
		{"192.168.0.162", interfaces, []pageHost{{"mbp.local", lanPage}}},
	} {
		if got := pageHosts(net.ParseIP(c.listen), c.interfaces, names); !reflect.DeepEqual(got, c.want) {
			t.Errorf("listen %s: %+v, want %+v", c.listen, got, c.want)
		}
	}
}

// A code is square in a terminal: each row holds two rows of modules, the
// code and its quiet zone in full, with the colors reset at every line's end.
func TestACodeIsDrawnTwoModulesACharacter(t *testing.T) {
	block, err := qrBlock("http://mbp.tail1.ts.net:7323/#pair=Ty4JNIoW4LMhg2AvEZb8aFbBdUjp68zJVn272BHAbXo")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
	width := strings.Count(lines[0], "▀")
	if width < 21+2*quietZone || len(lines) != (width+1)/2 {
		t.Fatalf("%d lines of %d modules", len(lines), width)
	}
	for _, line := range lines {
		if strings.Count(line, "▀") != width || !strings.HasSuffix(line, "\x1b[0m") {
			t.Fatalf("uneven line %q", line)
		}
	}
	if terminal(&strings.Builder{}) {
		t.Fatal("a buffer is no terminal")
	}
}
