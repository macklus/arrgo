package load

import "syscall"

// Lower gives the process pid the lowest CPU priority but one (nice 10) and the idle disk
// class, so a helper program (ffprobe, yt-dlp) runs on what the machine has left. Errors are
// ignored: the program just runs at normal priority.
func Lower(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, pid, 10)
	const whoProcess, classIdle = 1, 3
	_, _, _ = syscall.Syscall(syscall.SYS_IOPRIO_SET, whoProcess, uintptr(pid), classIdle<<13)
}
