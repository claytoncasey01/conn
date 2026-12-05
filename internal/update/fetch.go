package update

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	checkTimeout = 5 * time.Second

	maxLocationBytes = 512

	maxTagBytes = 64

	dialTimeout = 3 * time.Second

	tlsHandshakeTimeout = 3 * time.Second

	// GitHub answers a HEAD in well under a second, so a longer wait is a stuck server.
	responseHeaderTimeout = 3 * time.Second

	dialFallbackDelay = 300 * time.Millisecond

	// Keep-alives are off, so any positive value does; zero would mean no limit.
	idleConnectionTimeout = time.Second

	expectContinueTimeout = 0

	// Zero would mean no limit, so one is the smallest bound.
	maxConnections = 1

	// GitHub's security headers take a few kilobytes: this leaves room and stops a flood.
	maxHeaderBytes = 64 << 10

	clientName = "conn-app"

	// The release workflow uploads it with the app's zip, and install.sh asks for it too.
	appChecksumsName = "checksums-app.txt"
)

// Sentinel errors for what was wrong with the answer.
var (
	errBadBase     = errors.New("the releases address is not usable")
	errNoRedirect  = errors.New("the answer did not point to a release")
	errStatus      = errors.New("unexpected status")
	errRequest     = errors.New("the request failed")
	errBadLocation = errors.New("bad redirect location")
	errAppStatus   = errors.New("unexpected status for the release's app file")
)

func redirectStatuses() []int {
	return []int{
		http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect,
	}
}

// NewClient returns the HTTP client for the check.
func NewClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:       dialTimeout,
			FallbackDelay: dialFallbackDelay,
			KeepAlive:     -1,
		}).DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    tlsHandshakeTimeout,
		ResponseHeaderTimeout:  responseHeaderTimeout,
		ExpectContinueTimeout:  expectContinueTimeout,
		IdleConnTimeout:        idleConnectionTimeout,
		MaxIdleConns:           maxConnections,
		MaxIdleConnsPerHost:    maxConnections,
		MaxConnsPerHost:        maxConnections,
		MaxResponseHeaderBytes: maxHeaderBytes,
		DisableKeepAlives:      true,
		ForceAttemptHTTP2:      true,
	}

	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Jar:     nil,
		Timeout: checkTimeout,
	}
}

// Latest asks base (the releases address) where /latest points and returns the release tag.
func Latest(ctx context.Context, client *http.Client, base string) (string, error) {
	baseURL, err := parseBase(base)
	if err != nil {
		return "", err
	}

	requestURL := baseURL.JoinPath("latest")

	response, err := head(ctx, client, requestURL, "asking for the latest release")
	if err != nil {
		return "", err
	}

	defer func() { _ = response.Body.Close() }()

	if slices.Contains(redirectStatuses(), response.StatusCode) {
		locations := response.Header.Values("Location")
		if len(locations) != 1 {
			return "", fmt.Errorf("%d location headers: %w", len(locations), errBadLocation)
		}

		basePath := strings.TrimRight(baseURL.Path, "/")

		return tagFrom(locations[0], requestURL, basePath)
	}

	return "", statusError(response.StatusCode)
}

// AppAttached asks base whether the app is attached to the release tag.
func AppAttached(ctx context.Context, client *http.Client, base, tag string) (bool, error) {
	baseURL, err := parseBase(base)
	if err != nil {
		return false, err
	}

	if len(tag) > maxTagBytes {
		return false, fmt.Errorf("asking whether the release has its app: %w", errTagTooLong)
	}

	if !versionPattern.MatchString(tag) {
		return false, fmt.Errorf("asking whether the release has its app: %w", errNotVersion)
	}

	requestURL := baseURL.JoinPath("download", tag, appChecksumsName)

	response, err := head(ctx, client, requestURL, "asking whether the release has its app")
	if err != nil {
		return false, err
	}

	defer func() { _ = response.Body.Close() }()

	return attachedFrom(response.StatusCode)
}

// GitHub redirects an attached file to its storage host; a server serving it answers 200.
func attachedFrom(status int) (bool, error) {
	if status == http.StatusOK {
		return true, nil
	}

	if slices.Contains(redirectStatuses(), status) {
		return true, nil
	}

	if status == http.StatusNotFound {
		return false, nil
	}

	return false, fmt.Errorf("status %d: %w", status, errAppStatus)
}

func head(
	ctx context.Context,
	client *http.Client,
	target *url.URL,
	doing string,
) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, target.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", errBadBase)
	}

	request.Header.Set("User-Agent", clientName)

	response, err := client.Do(request)
	if err != nil {
		return nil, requestError(doing, err)
	}

	return response, nil
}

// No user, query or fragment: nothing but the path reaches the request, and no credential.
func parseBase(base string) (*url.URL, error) {
	baseURL, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("the releases address is not an address: %w", errBadBase)
	}

	if baseURL.User != nil {
		return nil, fmt.Errorf("the releases address has a user: %w", errBadBase)
	}

	if baseURL.RawQuery != "" {
		return nil, fmt.Errorf("the releases address has a query: %w", errBadBase)
	}

	if baseURL.ForceQuery {
		return nil, fmt.Errorf("the releases address has a query: %w", errBadBase)
	}

	if baseURL.Fragment != "" {
		return nil, fmt.Errorf("the releases address has a fragment: %w", errBadBase)
	}

	if !slices.Contains(schemes(), baseURL.Scheme) {
		return nil, fmt.Errorf("the releases address is not http or https: %w", errBadBase)
	}

	if baseURL.Host == "" {
		return nil, fmt.Errorf("the releases address has no host: %w", errBadBase)
	}

	return baseURL, nil
}

func schemes() []string { return []string{"http", "https"} }

// net/http's error can hold text the server sent, so only a context error is kept.
func requestError(doing string, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w: %w", doing, errRequest, context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("%s: %w: %w", doing, errRequest, context.Canceled)
	default:
		return fmt.Errorf("%s: %w", doing, errRequest)
	}
}

func statusError(status int) error {
	if status < http.StatusOK {
		return fmt.Errorf("status %d: %w", status, errStatus)
	}

	if status < http.StatusMultipleChoices {
		return fmt.Errorf("status %d: %w", status, errNoRedirect)
	}

	return fmt.Errorf("status %d: %w", status, errStatus)
}

func tagFrom(location string, request *url.URL, basePath string) (string, error) {
	if location == "" {
		return "", fmt.Errorf("no location: %w", errBadLocation)
	}

	if len(location) > maxLocationBytes {
		return "", fmt.Errorf("location too long: %w", errBadLocation)
	}

	target, err := request.Parse(location)
	if err != nil {
		return "", fmt.Errorf("location is not an address: %w", errBadLocation)
	}

	if target.Scheme != request.Scheme {
		return "", fmt.Errorf("location has another scheme: %w", errBadLocation)
	}

	if target.Host != request.Host {
		return "", fmt.Errorf("location has another host: %w", errBadLocation)
	}

	if target.User != nil {
		return "", fmt.Errorf("location has a user: %w", errBadLocation)
	}

	if target.RawQuery != "" {
		return "", fmt.Errorf("location has a query: %w", errBadLocation)
	}

	if target.Fragment != "" {
		return "", fmt.Errorf("location has a fragment: %w", errBadLocation)
	}

	if target.RawPath != "" {
		return "", fmt.Errorf("location has an encoded path: %w", errBadLocation)
	}

	return tagIn(target.Path, basePath)
}

func tagIn(path, basePath string) (string, error) {
	tag, found := strings.CutPrefix(path, basePath+"/tag/")
	if !found {
		return "", fmt.Errorf("location is not a tag of this repository: %w", errBadLocation)
	}

	if len(tag) > maxTagBytes {
		return "", fmt.Errorf("tag too long: %w", errBadLocation)
	}

	if !versionPattern.MatchString(tag) {
		return "", fmt.Errorf("tag is not a version: %w", errBadLocation)
	}

	return tag, nil
}
