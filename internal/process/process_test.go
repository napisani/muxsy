package process_test

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/process"
)

func TestDescendsFollowsTheTree(t *testing.T) {
	child := exec.Command("sleep", "5")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	if parent, err := process.Parent(child.Process.Pid); err != nil || parent != os.Getpid() {
		t.Fatalf("parent=%d err=%v", parent, err)
	}
	if !process.Descends(child.Process.Pid, os.Getpid()) || !process.Descends(os.Getpid(), os.Getpid()) {
		t.Fatal("a child does not descend from its parent")
	}
	if process.Descends(os.Getpid(), child.Process.Pid) {
		t.Fatal("a parent descends from its child")
	}
	if process.Descends(1<<22+12345, os.Getpid()) {
		t.Fatal("a missing process descends")
	}
}

func TestNameIsTheProgramAProcessRuns(t *testing.T) {
	child := exec.Command("sleep", "5")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	if name, err := process.Name(child.Process.Pid); err != nil || name != "sleep" && name != "coreutils" {
		t.Fatalf("name=%q err=%v", name, err)
	}
	if name, err := process.Name(1<<22 + 12345); err == nil {
		t.Fatalf("a missing process is named %q", name)
	}
}

func TestAncestryRunsFromAProcessToInit(t *testing.T) {
	chain := process.Ancestry(os.Getpid())
	if len(chain) < 2 || chain[0] != os.Getpid() || chain[1] != os.Getppid() || chain[len(chain)-1] != 1 {
		t.Fatalf("ancestry=%v", chain)
	}
	if chain := process.Ancestry(1<<22 + 12345); len(chain) != 1 {
		t.Fatalf("a missing process's ancestry is %v, not itself alone", chain)
	}
}

func TestPeerPIDIsTheOtherEnd(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "mxsp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	listener, err := net.Listen("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		if conn, err := net.Dial("unix", filepath.Join(dir, "s.sock")); err == nil {
			defer conn.Close()
			_, _ = conn.Read(make([]byte, 1))
		}
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// SAFETY: a "unix" listener accepts *net.UnixConn.
	if pid, err := process.PeerPID(conn.(*net.UnixConn)); err != nil || pid != os.Getpid() {
		t.Fatalf("pid=%d err=%v", pid, err)
	}
}
