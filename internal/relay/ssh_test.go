package relay_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/relay"
)

func TestRelayBootstrapDoesNotReuseAStaleSSHMaster(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ssh := `#!/bin/sh
for arg do
    case "$arg" in
        BatchMode=yes) batch=yes ;;
        ControlMaster=no) standalone=yes ;;
        ControlPath=none) no_socket=yes ;;
    esac
done
if [ "$batch/$standalone/$no_socket" != yes/yes/yes ]; then
    printf 'mux_client: old connection no longer responds\n' >&2
    exit 255
fi
case "$arg" in
    *'daemon ensure'*) printf '{"host":"peer","port":7323}\n' ;;
    *'host pair'*) printf '{"code":"pairing-fixture"}\n' ;;
    *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(ssh), 0o700); err != nil {
		t.Fatal(err)
	}
	transport := relay.NewSSH(host.Config{Name: "peer", Target: "peer.tailnet"}, t.TempDir())
	reach, err := transport.Ensure(t.Context())
	if err != nil || reach.Host != "peer" || reach.Port != 7323 {
		t.Fatalf("ensure via fresh SSH: %+v, %v", reach, err)
	}
	code, err := transport.Code(t.Context(), "caller")
	if err != nil || code != "pairing-fixture" {
		t.Fatalf("pair via fresh SSH: %q, %v", code, err)
	}
}
