package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

func TestWriteLockLifetime(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		first, err := acquireWriteLock(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(dir, "scratchpad.lock"))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("lock mode = %v", info.Mode())
		}

		start := time.Now()
		if _, err := acquireWriteLock(t.Context(), dir); !errors.Is(err, errLockTimeout) || time.Since(start) != 10*time.Second {
			t.Fatalf("waiting for lock: %v after %v", err, time.Since(start))
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		time.AfterFunc(125*time.Millisecond, cancel)
		start = time.Now()
		if _, err := acquireWriteLock(ctx, dir); !errors.Is(err, context.Canceled) || time.Since(start) != 125*time.Millisecond {
			t.Fatalf("canceling wait: %v after %v", err, time.Since(start))
		}

		time.AfterFunc(100*time.Millisecond, func() { first.Close() })
		second, err := acquireWriteLock(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		defer second.Close()
		if next, err := second.Stat(); err != nil || !os.SameFile(info, next) {
			t.Fatalf("lock file replaced: %v, %v", next, err)
		}
	})
}

func TestWriteLockErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := acquireWriteLock(t.Context(), filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing directory: %v", err)
	}
	file, err := os.CreateTemp(dir, "closed")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if locked, err := tryWriteLock(file); locked || err == nil {
		t.Fatalf("closed file: got lock=%t, error=%v", locked, err)
	}
}
