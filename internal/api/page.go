package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// policy is strict because it can be: the page has no inline script or style, loads nothing from elsewhere and embeds
// nothing. Text from hosts that got into the page as markup could still not run or send anything.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

const placeholder = "phonehome: this binary was built without its web page, use `make build`.\n"

type page struct {
	files fs.FS
	index []byte
}

func newPage(files fs.FS) http.Handler {
	p := &page{}
	if files != nil {
		if index, err := fs.ReadFile(files, "index.html"); err == nil {
			p.files, p.index = files, index
		}
	}
	return p
}

func (p *page) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if p.files == nil {
		http.Error(w, placeholder, http.StatusNotImplemented)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "index.html" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(p.index) //nolint:errcheck
		return
	}
	if info, err := fs.Stat(p.files, name); err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(name, "assets/") { // the names carry a hash of the content
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeFileFS(w, r, p.files, name)
}
