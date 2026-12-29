//go:build !(darwin || dragonfly || freebsd || solaris || linux || netbsd || openbsd || windows)

package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
)

func tryWriteLock(*os.File) (bool, error) {
	return false, fmt.Errorf("%s: %w", runtime.GOOS, errors.ErrUnsupported)
}
