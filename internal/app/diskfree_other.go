//go:build !unix

package app

// freeBytes is unknown outside Unix systems.
func freeBytes(string) int64 { return 0 }
