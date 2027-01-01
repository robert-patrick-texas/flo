package api

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/front"
)

// The web pages: make web-build copies web/build to internal/api/web/build. Without them the API still works, and says so.
//
//go:embed all:web
var built embed.FS

const (
	frontPage = "index.html"
	foreverIn = "_app/immutable/" // the name of each file there changes with its content
)

// pages gives out the web pages: files, and the one front page for every address that a page of the app has.
type pages struct {
	files  fs.FS
	tags   map[string]string // ETag of each file
	policy string
}

func newPages(files fs.FS) (*pages, error) {
	if files == nil {
		sub, err := fs.Sub(built, "web/build")
		if err != nil {
			return nil, err
		}
		files = sub
	}
	p := &pages{files: files, tags: map[string]string{}}
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, name)
		sum := sha256.Sum256(data)
		p.tags[name] = `"` + hex.EncodeToString(sum[:12]) + `"`
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the web pages in this program cannot be read: %w", err)
	}
	var known struct {
		Scripts []string `json:"script_hashes"`
	}
	if data, err := fs.ReadFile(files, "csp.json"); err == nil {
		if err := json.Unmarshal(data, &known); err != nil {
			return nil, fmt.Errorf("csp.json of the web pages cannot be read: %w", err)
		}
	}
	p.policy = front.Policy(known.Scripts)
	return p, nil
}

// serve answers a request for a page or a file. below is the path that flo stands below, or nothing.
func (p *pages) serve(w http.ResponseWriter, r *http.Request, below string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "The web pages take only GET.", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	_, isFile := p.tags[name]
	switch {
	case isFile && name != "csp.json":
	case path.Ext(name) != "" && !strings.Contains(name, ":") && strings.HasPrefix(name, "_app/"), name == "csp.json":
		http.NotFound(w, r) // a file of an older release: the front page in its place would break the browser
		return
	default:
		name = frontPage
	}
	if _, there := p.tags[name]; !there {
		http.Error(w, "The web pages are not in this program. The API works. To build them: make web-build, then make build.", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-cache") // ask each time whether it changed
	if strings.HasPrefix(name, foreverIn) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	h.Set("Vary", "Accept-Encoding")
	h.Set("Content-Type", kindOf(name))
	if name == frontPage && below != "" {
		p.serveBelow(w, r, below)
		return
	}
	h.Set("ETag", p.tags[name])
	file := name
	for _, c := range []struct{ word, ending string }{{"br", ".br"}, {"gzip", ".gz"}} {
		if _, there := p.tags[name+c.ending]; there && accepts(r, c.word) {
			h.Set("Content-Encoding", c.word)
			h.Set("ETag", p.tags[name+c.ending])
			file = name + c.ending
			break
		}
	}
	data, err := fs.ReadFile(p.files, file)
	if err != nil {
		http.Error(w, "The page cannot be read.", http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// serveBelow gives the front page for a path of a site. It is small, so each request makes it new, and nothing is kept.
func (p *pages) serveBelow(w http.ResponseWriter, r *http.Request, path string) {
	page, err := fs.ReadFile(p.files, frontPage)
	if err != nil {
		http.Error(w, "The page cannot be read.", http.StatusInternalServerError)
		return
	}
	page = front.Below(page, path)
	sum := sha256.Sum256(page)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:12])+`"`)
	w.Header().Set("Content-Security-Policy", front.Policy(front.Hashes(page)))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(page))
}

// kindOf names the type of a file. The list of the system differs from server to server.
func kindOf(name string) string {
	kinds := map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".json": "application/json",
		".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2", ".txt": "text/plain; charset=utf-8", ".webmanifest": "application/manifest+json"}
	if k := kinds[path.Ext(name)]; k != "" {
		return k
	}
	return "application/octet-stream"
}

func accepts(r *http.Request, word string) bool {
	return slices.ContainsFunc(strings.Split(strings.Join(r.Header.Values("Accept-Encoding"), ","), ","), func(part string) bool {
		name, rest, _ := strings.Cut(strings.TrimSpace(part), ";")
		return strings.EqualFold(strings.TrimSpace(name), word) && !regexp.MustCompile(`^\s*q=0(\.0*)?\s*$`).MatchString(rest)
	})
}

// pageParts are the first parts of the addresses of the web app: docs/design/screens.md.
var pageParts = []string{"admin", "alerts", "applications", "apps", "dashboards", "enterprise-servers", "explore", "groups", "help", "host-names", "hosts", "insight", "interfaces",
	"investigations", "labels", "organizations", "quality", "routers", "servers", "sites", "tags", "wall", "welcome"}

// pageForm is a page as the browser counts it, up to its first ID. No address and no number fits.
var pageForm = regexp.MustCompile(`^/([a-z-]+)(/[a-z-]{1,30}){0,2}$`)

// pageName says that a page is one of the app, so nobody can fill the table of page views.
func pageName(name string) bool {
	m := pageForm.FindStringSubmatch(name)
	return m != nil && slices.Contains(pageParts, m[1])
}

// pageUse gives how often each page was opened in the past 30 days.
func (s *Server) pageUse(c *call) (any, error) {
	return listRows[apitypes.PageUse](c, s.DB, `SELECT to_jsonb(q) FROM (SELECT page, coalesce(sum(views) FILTER (WHERE day > current_date - 30), 0) AS views_30_days, max(day) AS last
		FROM page_view GROUP BY page ORDER BY 2 DESC, page LIMIT 1000) q`)
}
