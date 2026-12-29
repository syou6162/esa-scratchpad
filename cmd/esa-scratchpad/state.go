package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// チーム名 → 日付を含む完全なカテゴリ → 記事番号。本文やトークンは保存しない。
type postIndex map[string]map[string]postRef

type postRef struct {
	Number       int   `json:"number,omitempty"`
	PendingUntil int64 `json:"pending_until,omitempty"`
}

func stateDirPath() (string, error) {
	root := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(home) {
			return "", errors.New("ホームディレクトリには絶対パスを指定してください")
		}
		root = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(root, "esa-scratchpad"), nil
}

func stateDir() (string, error) {
	dir, err := stateDirPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// Windows でも読み取り中の posts.json を置換できるよう、保存側の
// Root.Rename と組み合わせて削除共有を許すハンドルを開く。
func openPostIndex(dir string) (*os.File, error) {
	return os.OpenInRoot(dir, "posts.json")
}

// 保存した番号を読み損ねると、作成済みの記事を新規作成しかねない。
func readPostIndex(dir string) (postIndex, error) {
	f, err := openPostIndex(dir)
	if errors.Is(err, os.ErrNotExist) {
		return make(postIndex), nil
	}
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return nil, fmt.Errorf("posts.json の読み込みに失敗しました: %w", err)
	}
	path := filepath.Join(dir, "posts.json")
	var index postIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf("%s の読み込みに失敗しました: %w", path, err)
	}
	invalid := fmt.Errorf("%s の記事番号または作成状態が不正です", path)
	if index == nil {
		return nil, invalid
	}
	for _, posts := range index {
		if posts == nil {
			return nil, invalid
		}
		for _, ref := range posts {
			known := ref.Number > 0 && ref.PendingUntil == 0
			pending := ref.Number == 0 && ref.PendingUntil > 0
			if !known && !pending {
				return nil, invalid
			}
		}
	}
	return index, nil
}

// 呼び出し側が scratchpad.lock を保持する。置換するのは posts.json だけ。
func (index postIndex) save(dir, team, category string, ref postRef) error {
	if index[team] == nil {
		index[team] = make(map[string]postRef)
	}
	if ref == (postRef{}) {
		delete(index[team], category)
	} else {
		index[team][category] = ref
	}

	f, err := os.CreateTemp(dir, ".posts-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(index)
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Rename(filepath.Base(f.Name()), "posts.json")
}
