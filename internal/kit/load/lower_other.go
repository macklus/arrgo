//go:build !linux

package load

// Lower does nothing outside Linux.
func Lower(pid int) {}
