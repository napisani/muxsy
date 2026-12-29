package process

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Name is the name of the program pid runs.
func Name(pid int) (string, error) {
	name, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	return strings.TrimSpace(string(name)), err
}

// Parent is pid's parent process.
func Parent(pid int) (int, error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, err
	}
	// The command, in parentheses, may itself hold spaces and parentheses.
	_, rest, ok := strings.Cut(string(stat), ") ")
	fields := strings.Fields(rest)
	if !ok || len(fields) < 2 {
		return 0, fmt.Errorf("read the parent of %d: malformed stat", pid)
	}
	return strconv.Atoi(fields[1])
}
