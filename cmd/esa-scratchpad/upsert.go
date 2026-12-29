package main

import (
	"errors"
	"strings"

	"github.com/syou6162/esa-go/scratchpad"
)

func validateMatchLine(text, line string) error {
	if line == "" || strings.TrimSpace(line) != line || strings.ContainsFunc(line, isTerminalControl) {
		return errors.New("--match-line は前後の空白や制御文字を含まない空でない1行で指定してください")
	}
	if countLine(text, line) != 1 {
		return errors.New("--match-line と完全に一致する行を本文に1行だけ含めてください")
	}
	return nil
}

func countLine(text, line string) int {
	count := 0
	for s := range strings.SplitSeq(text, "\n") {
		if s == line {
			count++
		}
	}
	return count
}

// 最初の一致だけで置換すると、同じ識別行を含む別のメモを上書きしかねない。
func findByLine(entries scratchpad.Entries, line string) (*scratchpad.Entry, error) {
	var found *scratchpad.Entry
	for i := range entries {
		n := countLine(entries[i].Text, line)
		if n == 0 {
			continue
		}
		if n > 1 || found != nil {
			return nil, errors.New("--match-line と一致する行が複数あります。list と get で対象を確認してください")
		}
		found = &entries[i]
	}
	return found, nil
}

// 本文が競合しなくても、別端末が同じ識別行を別のメモに追加していることがある。
func matchesUpsertTarget(body, line string, id scratchpad.TimestampID) bool {
	entries, err := scratchpad.ParseEntries(body)
	if err != nil {
		return false
	}
	target, err := findByLine(entries, line)
	return err == nil && target != nil && target.TimestampID == id
}
