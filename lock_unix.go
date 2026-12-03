//go:build !windows

package main

import (
	"golang.org/x/sys/unix"
	"os"
)

func alive(pid int) bool { e := unix.Kill(pid, 0); return e == nil || e == unix.EPERM }
func lockState(path string) (func(), error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	e = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if e != nil {
		f.Close()
		return nil, e
	}
	return func() { f.Close() }, nil
}
