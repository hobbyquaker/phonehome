package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestEverySettingIsDocumented compares the variables in the code with docs/configuration.md, in both directions.
func TestEverySettingIsDocumented(t *testing.T) {
	root := filepath.Join("..", "..")
	raw, err := os.ReadFile(filepath.Join(root, "docs", "configuration.md"))
	if err != nil {
		t.Fatal(err)
	}
	name := regexp.MustCompile(`\bPHF?_[A-Z_]*[A-Z]\b`)
	written := map[string]bool{}
	for _, v := range name.FindAllString(string(raw), -1) {
		written[v] = true
	}
	used := map[string]bool{}
	quoted := regexp.MustCompile(`"(PHF?_[A-Z_]*[A-Z])"`)
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			for _, m := range quoted.FindAllSubmatch(src, -1) {
				used[string(m[1])] = true
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(used) < 40 {
		t.Fatalf("only %d variables found in the code", len(used))
	}
	for v := range used {
		if !written[v] {
			t.Errorf("%s is not in docs/configuration.md", v)
		}
	}
	for v := range written {
		if !used[v] {
			t.Errorf("docs/configuration.md names %s, which no program reads", v)
		}
	}
}
