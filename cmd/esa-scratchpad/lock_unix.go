//go:build darwin || dragonfly || freebsd || solaris || linux || netbsd || openbsd

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func tryWriteLock(file *os.File) (bool, error) {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	switch err {
	case nil:
		return true, nil
	case unix.EWOULDBLOCK, unix.EINTR:
		return false, nil
	default:
		return false, err
	}
}
