package desk

import (
	"net/url"
	"strings"
)

// Link is where a link the page follows goes.
type Link int

// The three places a link can go.
const (
	LinkInApp Link = iota
	LinkBrowser
	// LinkRefused is anything but an http or https address: another scheme could start a program.
	LinkRefused
)

// LinkTarget is where a link to rawURL goes from a window that shows the server at serverURL.
func LinkTarget(rawURL, serverURL string) Link {
	link, err := url.Parse(rawURL)
	if err != nil {
		return LinkRefused
	}

	if !isWeb(link) {
		return LinkRefused
	}

	server, err := url.Parse(serverURL)
	if err != nil {
		return LinkBrowser
	}

	if origin(link) == origin(server) {
		return LinkInApp
	}

	return LinkBrowser
}

func isWeb(address *url.URL) bool {
	if address.Host == "" {
		return false
	}

	switch strings.ToLower(address.Scheme) {
	case "http", "https":
		return true
	default:
		return false
	}
}

func origin(address *url.URL) string {
	return strings.ToLower(address.Scheme + "://" + address.Host)
}
