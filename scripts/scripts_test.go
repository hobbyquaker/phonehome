// Package scripts has the tests of the shell scripts beside it.
package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func section(t *testing.T, version, changelog string) (string, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(file, []byte(changelog), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("./changelog-section.sh", version, file)
	cmd.Env = append(os.Environ(), "GITHUB_REPOSITORY=")
	out, err := cmd.Output()
	return string(out), err
}

func TestReleaseNotes(t *testing.T) {
	log := `# Changelog

## 1.1.0 (2026-01-02)

- See [docs/a.md](docs/a.md) and [b](./docs/b.md#part), [web](https://example.org/x_(y)), [here](#there), [mail](mailto:me@example.org).
- 100% & \\ stay [as](CHANGELOG.md) they are

## 1.0.0

- old [x](x.md)
`
	const base = "https://github.com/hobbyquaker/phonehome/blob/v1.1.0/"
	want := "- See [docs/a.md](" + base + "docs/a.md) and [b](" + base + "docs/b.md#part), [web](https://example.org/x_(y)), [here](#there), [mail](mailto:me@example.org).\n" +
		"- 100% & \\\\ stay [as](" + base + "CHANGELOG.md) they are\n"
	for _, v := range []string{"1.1.0", "v1.1.0"} {
		if got, err := section(t, v, log); err != nil || got != want {
			t.Errorf("%s: %v\n%s\n%s", v, err, got, want)
		}
	}
	if _, err := section(t, "2.0.0", log); err == nil {
		t.Error("a release without notes")
	}
}

// The real changelog: no link of any version is dead in the notes of its release.
func TestChangelogLinks(t *testing.T) {
	raw, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for line := range strings.Lines(string(raw)) {
		if v, ok := strings.CutPrefix(line, "## "); ok {
			n++
			got, err := section(t, strings.Fields(v)[0], string(raw))
			if err != nil || strings.Contains(strings.ReplaceAll(strings.ReplaceAll(got, "](https://", ""), "](#", ""), "](") {
				t.Errorf("%s: %v\n%s", v, err, got)
			}
		}
	}
	if n == 0 {
		t.Error("no version")
	}
}
