package host

import (
	"slices"
	"testing"

	"github.com/napisani/muxsy/internal/command"
)

func TestAConnectorRunsTheCommandOnTheOtherHost(t *testing.T) {
	ssh := command.NewSSH("nick@supermicro", "/cache")
	argv := []string{"muxsy", "internal", "attach-client", "--id", "mbp.ttys004"}
	plain := SSHConnector{SSH: ssh}.Command(argv...)
	if !slices.Equal(plain, ssh.Interactive(argv[0], argv[1:]...)) {
		t.Fatalf("ssh=%q", plain)
	}
	mosh := MoshConnector{SSH: ssh}.Command(argv...)
	split := slices.Index(mosh, FallbackSeparator)
	if split < 0 || mosh[0] != "mosh" || !slices.Equal(mosh[split+1:], plain) {
		t.Fatalf("mosh=%q", mosh)
	}
}
