package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/claytoncasey01/conn/internal/secret"
)

const (
	apiRoot = "/api"

	textUnauthorized = "unauthorized"

	// A browser's WebSocket sends no custom header, and a subprotocol never reaches a URL or a log.
	protocolHeader         = "Sec-WebSocket-Protocol"
	terminalProtocol       = "conn.term.v1"
	keyProtocolPrefix      = "conn.key."
	terminalProtocolsCount = 2
	maxProtocolHeaderBytes = 128
	headerSpace            = " \t"

	policyFormat = "default-src 'self'; script-src 'self'; " +
		"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
		"font-src 'self' data: https://fonts.gstatic.com; img-src 'self' data:; " +
		"connect-src 'self' ws://%s; object-src 'none'; base-uri 'none'; " +
		"form-action 'none'; frame-ancestors 'none'"
)

type route func(w http.ResponseWriter, r *http.Request, urlPath string)

func (s *Server) serve(w http.ResponseWriter, r *http.Request, next route) {
	if !local(r) {
		sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

		return
	}

	w.Header().Set("Content-Security-Policy", fmt.Sprintf(policyFormat, r.Host))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// A link the page follows tells the next site nothing of Conn's address.
	w.Header().Set("Referrer-Policy", "no-referrer")

	// Routes match the path as sent, not decoded, as a browser's URL.pathname does.
	urlPath := r.URL.EscapedPath()

	if !underAPI(urlPath) {
		// The decoded path is checked too, so a path under /api only once decoded is refused.
		if !underAPI(r.URL.Path) {
			s.static(w, r.URL.Path)

			return
		}
	}

	if !s.admitted(w, r, urlPath) {
		return
	}

	next(w, r, urlPath)
}

func underAPI(urlPath string) bool {
	if urlPath == apiRoot {
		return true
	}

	return strings.HasPrefix(urlPath, apiRoot+"/")
}

// A WebSocket handshake cannot send Authorization, so its secret rides a subprotocol, not a URL.
func (s *Server) admitted(w http.ResponseWriter, r *http.Request, urlPath string) bool {
	if !sameOrigin(r) {
		sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

		return false
	}

	presented := bearer(r.Header.Values(secret.Header))

	if terminalHandshake(r, urlPath) {
		if !ownOrigin(r) {
			sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

			return false
		}

		presented = terminalKey(r.Header)
	}

	if !s.Secret.Matches(presented) {
		w.Header().Set("WWW-Authenticate", secret.Scheme)
		sendJSON(w, http.StatusUnauthorized, errorBody{Error: textUnauthorized})

		return false
	}

	return true
}

// A same-origin GET carries no Origin, so none is allowed.
func sameOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")

	switch len(origins) {
	case 0:
		return true
	case 1:
		return origins[0] == "http://"+r.Host
	default:
		return false
	}
}

// A browser always sends an Origin with a handshake, so one without is not the page's.
func ownOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 {
		return false
	}

	return origins[0] == "http://"+r.Host
}

func bearer(values []string) string {
	if len(values) != 1 {
		return ""
	}

	token, found := strings.CutPrefix(values[0], secret.Scheme+" ")
	if !found {
		return ""
	}

	return token
}

func terminalHandshake(r *http.Request, urlPath string) bool {
	if r.Method != http.MethodGet {
		return false
	}

	_, found := terminalID(urlPath)
	if !found {
		return false
	}

	return asksForWebSocket(r.Header)
}

func asksForWebSocket(header http.Header) bool {
	if !hasToken(header, "Upgrade", "websocket") {
		return false
	}

	return hasToken(header, "Connection", "upgrade")
}

func hasToken(header http.Header, name, token string) bool {
	for _, value := range header.Values(name) {
		for part := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}

	return false
}

func terminalKey(header http.Header) string {
	if len(header.Values(secret.Header)) != 0 {
		return ""
	}

	values := header.Values(protocolHeader)
	if len(values) != 1 {
		return ""
	}

	if len(values[0]) > maxProtocolHeaderBytes {
		return ""
	}

	protocols := strings.Split(values[0], ",")
	if len(protocols) != terminalProtocolsCount {
		return ""
	}

	if strings.Trim(protocols[0], headerSpace) != terminalProtocol {
		return ""
	}

	key, found := strings.CutPrefix(strings.Trim(protocols[1], headerSpace), keyProtocolPrefix)
	if !found {
		return ""
	}

	return key
}
