package lang

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// literals returns every string in the code of the server outside of this package, constants joined with + as one.
func literals(t *testing.T) map[string]string {
	out := map[string]string{}
	for _, root := range []string{"../../internal", "../../cmd/phonehome"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "sim" || d.Name() == "licenses" || d.Name() == "lang" && path != root) {
				return filepath.SkipDir
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
					s, _ := strconv.Unquote(l.Value)
					out[s] = path
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

var german = regexp.MustCompile(`[äöüÄÖÜß„“]|\b(nicht|kein|keine|ist|sind|wird|wurde|und|oder|bitte|Bitte|Gerät|unter)\b`)

func TestCatalogue(t *testing.T) {
	used := literals(t)
	for text, path := range used {
		if _, ok := english[text]; !ok && names[text] == "" && german.MatchString(text) {
			t.Errorf("%s: no English for %q", path, text)
		}
	}
	verbs := regexp.MustCompile(`%[a-z]`)
	for de, en := range english {
		if _, ok := used[de]; !ok && !strings.HasPrefix(de, dnsAt) && !strings.HasPrefix(de, unknownDevice) {
			t.Errorf("no longer used: %q", de)
		}
		if a, b := verbs.FindAllString(de, -1), verbs.FindAllString(en, -1); strings.Join(a, "") != strings.Join(b, "") {
			t.Errorf("%q and %q have other gaps", de, en)
		}
		if german.MatchString(strings.NewReplacer("“", "").Replace(en)) {
			t.Errorf("German in %q", en)
		}
	}
}

func TestWords(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{EN.Dest("DNS bei Example"), "DNS at Example"}, {DE.Dest("DNS bei Example"), "DNS bei Example"},
		{EN.Dest("Netflix"), "Netflix"}, {EN.Dests("Netflix, Uhrzeit"), "Netflix, Time"},
		{EN.Device(UnknownDevice("…01:02")), "Unknown device …01:02"}, {EN.Device("tv"), "tv"},
		{EN.Bytes(1234567), "1.2 MB"}, {DE.Bytes(1234567), "1,2 MB"},
		{DE.Err(Errorf(errors.New("x"), "NetBox antwortet mit %s", "500")), "NetBox antwortet mit 500: x"},
		{Errorf(nil, "NetBox antwortet mit %s", "100%d").Error(), "NetBox answers with 100%d"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
	for v, want := range map[string]Code{"": EN, "de": DE, "de-AT,en": DE, "en-US,de": EN, "den": EN, "*": EN} {
		if got := Of(&http.Request{Header: http.Header{"Accept-Language": {v}}}); got != want {
			t.Errorf("%q: %s", v, got)
		}
	}
}
