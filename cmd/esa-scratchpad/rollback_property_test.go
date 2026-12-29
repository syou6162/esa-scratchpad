package main

import (
	"slices"
	"testing"

	"pgregory.net/rapid"
)

// 許可タグを取り除き、残るタグが重複も含めて同じなら、順序にかかわらず復元できる。
func TestRollbackTagsProperty(t *testing.T) {
	t.Setenv(allowedTagsEnv, exampleTags)
	protected := func(tags []string) []string {
		rest := slices.DeleteFunc(slices.Clone(tags), func(tag string) bool {
			return tag == "卓球" || tag == "読書"
		})
		slices.Sort(rest)
		return rest
	}
	tags := rapid.SliceOfN(rapid.SampledFrom([]string{"卓球", "読書", "卓球部", "月曜日", "火曜日", "手動"}), 0, 10)
	rapid.Check(t, func(t *rapid.T) {
		current := tags.Draw(t, "current")
		var target []string
		switch rapid.IntRange(0, 3).Draw(t, "change") {
		case 0:
			target = slices.Clone(current)
			slices.Reverse(target)
		case 1:
			target = slices.Concat(protected(current), []string{"読書", "卓球"})
		case 2:
			current = append(current, "月曜日")
			target = append(slices.Clone(current), "月曜日")
		case 3:
			target = tags.Draw(t, "target")
		}
		originalCurrent, originalTarget := slices.Clone(current), slices.Clone(target)
		wantOK := slices.Equal(protected(current), protected(target))
		err := checkRollbackTags(current, target)
		if (err == nil) != wantOK {
			t.Fatalf("%q -> %q: got %v, want success=%t", originalCurrent, originalTarget, err, wantOK)
		}
		if !slices.Equal(current, originalCurrent) || !slices.Equal(target, originalTarget) {
			t.Fatalf("inputs changed: %q -> %q became %q -> %q", originalCurrent, originalTarget, current, target)
		}
	})
}
