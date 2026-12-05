package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/claytoncasey01/conn/internal/app"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/desk"
	"github.com/claytoncasey01/conn/internal/instance"
	"github.com/claytoncasey01/conn/internal/secret"
)

const (
	// Liveness only: the server answers it before any other route, so only a gone server fails it.
	probePath = "/api/health"

	probeTimeout = desk.ProbeTimeout

	// Longer than the 2 s desk waits between probes, so one connection serves them all.
	probeIdleTimeout = 5 * time.Second

	probeKeepAlive = 15 * time.Second

	maxProbeHeaderBytes = 16 << 10

	maxProbeBodyBytes = 1 << 10

	probeIdleConnections = 1

	probeTLSHandshakeTimeout = probeTimeout

	probeExpectContinueTimeout = 0

	failTitle = "Conn cannot open"
)

var errProbeStatus = errors.New("the server did not answer OK")

func (s *shell) deps(lookup config.LookupFunc, stderr io.Writer) desk.Deps {
	dataDir := config.FromEnv(lookup).DataDir
	client := newProbeClient()

	return desk.Deps{
		Start: func(ctx context.Context) (*app.Server, error) {
			return app.Start(ctx, lookup, stderr)
		},
		Holder: func() (instance.Holder, bool, error) {
			return instance.Running(dataDir)
		},
		Probe: func(ctx context.Context, url string, key secret.Secret) error {
			return probe(ctx, client, url, key)
		},
		Open:  s.open,
		Fail:  s.fail,
		After: time.After,
	}
}

// The page's address holds the secret in its fragment, so it is never printed.
func (s *shell) open(page string) {
	s.shown.Store(&page)
	s.window.SetURL(page)
}

func (s *shell) shownURL() string {
	shown := s.shown.Load()
	if shown == nil {
		return ""
	}

	return *shown
}

// The quit runs on its own goroutine: the button's callback holds the main thread it needs.
func (s *shell) fail(message string) {
	dialog := s.app.Dialog.Error().SetTitle(failTitle).SetMessage(message)
	dialog.AddButton("Quit").SetAsDefault().OnClick(func() {
		go s.app.Quit()
	})
	dialog.Show()
}

func newProbeClient() *http.Client {
	dialer := &net.Dialer{Timeout: probeTimeout, KeepAlive: probeKeepAlive}

	return &http.Client{
		Transport: &http.Transport{
			Proxy:                  nil,
			DialContext:            dialer.DialContext,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    probeTLSHandshakeTimeout,
			ExpectContinueTimeout:  probeExpectContinueTimeout,
			DisableKeepAlives:      false,
			ForceAttemptHTTP2:      false,
			MaxIdleConns:           probeIdleConnections,
			MaxIdleConnsPerHost:    probeIdleConnections,
			MaxConnsPerHost:        probeIdleConnections,
			IdleConnTimeout:        probeIdleTimeout,
			ResponseHeaderTimeout:  probeTimeout,
			MaxResponseHeaderBytes: maxProbeHeaderBytes,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Jar:     nil,
		Timeout: probeTimeout,
	}
}

// An error names url, which never holds the secret.
func probe(ctx context.Context, client *http.Client, url string, key secret.Secret) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url+probePath, http.NoBody)
	if err != nil {
		return fmt.Errorf("building the probe of %s: %w", url, err)
	}

	request.Header.Set(secret.Header, key.Authorization())

	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("probing %s: %w", url, err)
	}

	defer func() { _ = response.Body.Close() }()

	// Reading the answer lets the connection be used again.
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxProbeBodyBytes))

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %s gave %s", errProbeStatus, url, response.Status)
	}

	return nil
}
