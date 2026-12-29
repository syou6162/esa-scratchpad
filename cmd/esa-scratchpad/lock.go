package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var errLockTimeout = errors.New("別の処理が実行中です。数秒後に再試行してください。")

// ロックは呼び出し側の Close で解放する。ファイルを削除・置換すると、
// 待機中のプロセスと新しいプロセスが別々のファイルをロックできてしまう。
func acquireWriteLock(ctx context.Context, dir string) (*os.File, error) {
	file, err := os.OpenFile(filepath.Join(dir, "scratchpad.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("ロックファイルを開けません: %w", err)
	}
	ctx, cancel := context.WithTimeoutCause(ctx, 10*time.Second, errLockTimeout)
	defer cancel()
	retry := time.NewTicker(50 * time.Millisecond)
	defer retry.Stop()
	for ctx.Err() == nil {
		locked, err := tryWriteLock(file)
		if err != nil {
			file.Close()
			return nil, fmt.Errorf("書き込みロックを取得できません: %w", err)
		}
		if locked {
			return file, nil
		}
		select {
		case <-ctx.Done():
		case <-retry.C:
		}
	}
	file.Close()
	return nil, context.Cause(ctx)
}
