package process

import "golang.org/x/sys/unix"

// Parent is pid's parent process.
func Parent(pid int) (int, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, err
	}
	if int(info.Proc.P_pid) != pid {
		return 0, unix.ESRCH
	}
	return int(info.Eproc.Ppid), nil
}
