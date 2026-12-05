// Package server is Conn's HTTP server: the API under /api and the page bundle.
package server

import (
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/claytoncasey01/conn/internal/gallery"
	"github.com/claytoncasey01/conn/internal/historyapi"
	"github.com/claytoncasey01/conn/internal/myprs"
	"github.com/claytoncasey01/conn/internal/newsession"
	"github.com/claytoncasey01/conn/internal/openwork"
	"github.com/claytoncasey01/conn/internal/provided"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/secret"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settingsapi"
	"github.com/claytoncasey01/conn/internal/themes"
)

// Host is the only address Conn listens on.
const Host = "127.0.0.1"

// DistMissing is the answer when the page bundle has no index.html.
const DistMissing = "dist missing: run bun run build in the conn repository folder"

const (
	shellName = "index.html"

	// Built assets carry a content hash in their name, so they never change once served.
	cacheAssets = "public, max-age=31536000, immutable"
	cacheFiles  = "no-cache"
	cacheAPI    = "no-store"

	textForbidden = "forbidden"
	textNotFound  = "not found"
	textMethod    = "method not allowed"
	textFailed    = "the server could not handle that request"
)

// Server answers Conn's HTTP requests.
type Server struct {
	UI                 fs.FS
	Clients            func() int
	Settings           *settingsapi.API
	Themes             *themes.Library
	Gallery            *gallery.API
	Provided           *provided.API
	Sessions           *sessions.Loop
	History            *historyapi.API
	HistoryOff         string
	Reviews            *reviews.Reviews
	MyPrs              *myprs.MyPrs
	Work               *openwork.Work
	NewSession         *newsession.API
	Logger             *log.Logger
	Secret             secret.Secret
	Terminals          *Terminals
	TerminalBackground func(colour pty.RGB)
}

type errorBody struct {
	Error string `json:"error"`
}

type healthBody struct {
	OK      bool `json:"ok"`
	Clients int  `json:"clients"`
}

// ServeHTTP refuses requests from off this machine, then serves the API and the page bundle.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.serve(w, r, s.dispatch)
}

func (s *Server) dispatch(w http.ResponseWriter, r *http.Request, urlPath string) {
	if urlPath == "/api/health" {
		sendJSON(w, http.StatusOK, healthBody{OK: true, Clients: s.clients()})

		return
	}

	if s.api(w, r, urlPath) {
		return
	}

	s.static(w, r.URL.Path)
}

func (s *Server) api(w http.ResponseWriter, r *http.Request, urlPath string) bool {
	owners := []func(http.ResponseWriter, *http.Request, string) bool{
		s.terminal, s.newSession, s.actions, s.work, s.history, s.tabs,
	}

	for _, owns := range owners {
		if owns(w, r, urlPath) {
			return true
		}
	}

	if s.services(w, r, urlPath) {
		return true
	}

	return s.sessions(w, r, urlPath)
}

func (s *Server) services(w http.ResponseWriter, r *http.Request, urlPath string) bool {
	if route, ours := gallery.RouteOf(urlPath); ours {
		if s.Gallery != nil {
			s.gallery(w, r, route)

			return true
		}
	}

	if route, ours := settingsapi.RouteOf(urlPath); ours {
		if s.Settings != nil {
			s.settings(w, r, route)

			return true
		}
	}

	if route, ours := provided.RouteOf(urlPath); ours {
		if s.Provided != nil {
			s.provided(w, r, route)

			return true
		}
	}

	if route, ours := themes.RouteOf(urlPath); ours {
		if s.Themes != nil {
			s.themes(w, r, route)

			return true
		}
	}

	return false
}

func (s *Server) clients() int {
	if s.Clients == nil {
		return 0
	}

	return s.Clients()
}

func (s *Server) static(w http.ResponseWriter, urlPath string) {
	name := s.fileName(urlPath)
	if !isFile(s.UI, name) {
		sendJSON(w, http.StatusServiceUnavailable, errorBody{Error: DistMissing})

		return
	}

	file, err := s.UI.Open(name)
	if err != nil {
		sendJSON(w, http.StatusServiceUnavailable, errorBody{Error: DistMissing})

		return
	}

	defer func() { _ = file.Close() }()

	w.Header().Set("Content-Type", contentType(path.Ext(name)))
	w.Header().Set("Cache-Control", cacheControl(name))
	w.WriteHeader(http.StatusOK)

	_, _ = io.Copy(w, file)
}

func (s *Server) fileName(urlPath string) string {
	// path.Clean of a rooted path never climbs above the root, so the name stays in the bundle.
	clean := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if clean == "" {
		return shellName
	}

	if !isFile(s.UI, clean) {
		return shellName
	}

	return clean
}

func isFile(fsys fs.FS, name string) bool {
	if fsys == nil {
		return false
	}

	if !fs.ValidPath(name) {
		return false
	}

	info, err := fs.Stat(fsys, name)
	if err != nil {
		return false
	}

	return info.Mode().IsRegular()
}

func contentType(extension string) string {
	switch extension {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json"
	case ".woff2":
		return "font/woff2"
	}

	return "application/octet-stream"
}

func cacheControl(name string) string {
	if strings.Contains("/"+name, "/assets/") {
		return cacheAssets
	}

	return cacheFiles
}

func local(r *http.Request) bool {
	if !loopbackName(withoutPort(r.Host)) {
		return false
	}

	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}

	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}

	if parsed.Scheme == "" {
		return false
	}

	if parsed.Host == "" {
		return false
	}

	return loopbackName(strings.ToLower(parsed.Hostname()))
}

func loopbackName(host string) bool {
	switch host {
	case "127.0.0.1", "localhost":
		return true
	}

	return false
}

// "localhost:" and "localhost:abc" keep their suffix, so they are refused.
func withoutPort(host string) string {
	name, digits, found := strings.CutLast(host, ":")
	if !found {
		return host
	}

	if digits == "" {
		return host
	}

	for _, char := range digits {
		if char < '0' {
			return host
		}

		if char > '9' {
			return host
		}
	}

	return name
}

func sendJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", cacheAPI)
	w.WriteHeader(code)

	_, _ = w.Write(marshalJSON(body))
}

// It gives the same text as a browser's JSON.stringify.
func marshalJSON(value any) []byte {
	var builder strings.Builder

	encoder := json.NewEncoder(&builder)
	encoder.SetEscapeHTML(false)

	err := encoder.Encode(value)
	if err != nil {
		return []byte("null")
	}

	return []byte(strings.TrimSuffix(builder.String(), "\n"))
}
