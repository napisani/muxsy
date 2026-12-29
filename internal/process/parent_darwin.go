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

// Name is the name of the program pid runs.
func Name(pid int) (string, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return "", err
	}
	if int(info.Proc.P_pid) != pid {
		return "", unix.ESRCH
	}
	return unix.ByteSliceToString(info.Proc.P_comm[:]), nil
}
