package desk_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/app"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/desk"
	"github.com/claytoncasey01/conn/internal/instance"
	"github.com/claytoncasey01/conn/internal/secret"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const runWait = 10 * time.Second

const deadURL = "http://127.0.0.1:1"

const startedURL = "<started>"

var (
	errNoAnswer             = errors.New("no answer")
	errNotOK                = errors.New("not a 200")
	errStartedOnAHeldFolder = errors.New("start was called on a held folder")
	errLockUnreadable       = errors.New("the lock file is unreadable")
	errServing              = errors.New("accept tcp 127.0.0.1:7777: the listener failed")
)

func errHeldMeanwhile() error {
	return fmt.Errorf("taking the folder: %w", instance.ErrHeld)
}

func TestDecide(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		running   bool
		holderURL string
		want      desk.Action
	}{
		{"a free lock is ours to take", false, "", desk.Own},
		{"a lock held with an address is one to attach to", true, deadURL, desk.Attach},
		{"a lock held without an address yet is one to wait for", true, "", desk.WaitForAddress},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := desk.Decide(tt.running, tt.holderURL)
			if got != tt.want {
				t.Errorf("Decide(%t, %q) = %v, want %v", tt.running, tt.holderURL, got, tt.want)
			}
		})
	}
}

func TestAddressWait(t *testing.T) {
	t.Parallel()

	if desk.AddressWait() < desk.MaxAddressWait {
		t.Errorf("the polls wait %s, want at least %s", desk.AddressWait(), desk.MaxAddressWait)
	}

	if desk.AddressWait() >= desk.MaxAddressWait+desk.ProbeEvery {
		t.Errorf("the polls wait %s, want less than one poll more than %s",
			desk.AddressWait(), desk.MaxAddressWait)
	}
}

type reply struct {
	holder  instance.Holder
	running bool
	err     error
}

func free() reply { return reply{holder: instance.Holder{}, running: false, err: nil} }

func heldKey() secret.Secret {
	key, err := secret.Parse(strings.Repeat("k", 43))
	if err != nil {
		panic("heldKey: the test's secret does not parse")
	}

	return key
}

func held(url string) reply {
	return reply{
		holder: instance.Holder{PID: 1, URL: url, Secret: heldKey()}, running: true, err: nil,
	}
}

func holderFails(err error) reply {
	return reply{holder: instance.Holder{}, running: false, err: err}
}

type scenario struct {
	replies             []reply
	probes              []error
	startErrs           []error
	cancelAfterOpens    int
	cancelAfterProbes   int
	endServerAfterOpens int
	cancelOnWait        bool
	startEndedWith      error
	env                 map[string]string
	cancel              context.CancelFunc

	asked     int
	probed    int
	starts    int
	endServer context.CancelFunc
	opened    []string
	pages     []string
	probeKeys []secret.Secret
	started   []*app.Server
	startDone <-chan struct{}
	failed    []string
}

func (s *scenario) holder() (instance.Holder, bool, error) {
	index := min(s.asked, len(s.replies)-1)
	s.asked++

	return s.replies[index].holder, s.replies[index].running, s.replies[index].err
}

func (s *scenario) probe(_ context.Context, _ string, key secret.Secret) error {
	index := min(s.probed, len(s.probes)-1)
	s.probed++
	s.probeKeys = append(s.probeKeys, key)

	if s.probed == s.cancelAfterProbes {
		s.cancel()
	}

	return s.probes[index]
}

func (s *scenario) open(page string) {
	s.pages = append(s.pages, page)
	url, _, _ := strings.Cut(page, "/#")
	s.opened = append(s.opened, url)

	if len(s.opened) == s.cancelAfterOpens {
		s.cancel()
	}

	if len(s.opened) == s.endServerAfterOpens {
		s.endServer()
	}
}

func (s *scenario) fail(message string) { s.failed = append(s.failed, message) }

func (s *scenario) startEnded() (*app.Server, error) {
	server := app.Ended(deadURL, s.startEndedWith)
	s.started = append(s.started, server)

	return server, nil
}

func (s *scenario) start(ctx context.Context) (*app.Server, error) {
	s.startDone = ctx.Done()

	index := min(s.starts, len(s.startErrs)-1)
	s.starts++

	if s.startEndedWith != nil {
		return s.startEnded()
	}

	if index >= 0 {
		if s.startErrs[index] != nil {
			return nil, s.startErrs[index]
		}
	}

	serverCtx, endServer := context.WithCancel(ctx)
	s.endServer = endServer

	server, err := app.Start(serverCtx, lookupFrom(s.env), io.Discard)
	if err != nil {
		return nil, fmt.Errorf("starting a real server: %w", err)
	}

	s.started = append(s.started, server)

	return server, nil
}

func instantly(time.Duration) <-chan time.Time {
	fired := make(chan time.Time, 1)
	fired <- time.Time{}

	return fired
}

func (s *scenario) deps() desk.Deps {
	return desk.Deps{
		Start:  s.start,
		Holder: s.holder,
		Probe:  s.probe,
		Open:   s.open,
		Fail:   s.fail,
		After:  s.after,
	}
}

func (s *scenario) after(wait time.Duration) <-chan time.Time {
	if s.cancelOnWait {
		s.cancel()

		return nil
	}

	return instantly(wait)
}

func TestRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                string
		replies             []reply
		probes              []error
		startErrs           []error
		cancelAfterOpens    int
		cancelAfterProbes   int
		endServerAfterOpens int
		cancelOnWait        bool
		startEndedWith      error
		wantErr             error
		wantOpened          []string
		wantStarts          int
		wantFails           int
		wantFailHas         []string
		wantStopped         bool
	}{
		{
			name:    "a free lock is owned, and the end of the context stops the server it started",
			replies: []reply{free()}, cancelAfterOpens: 1, wantErr: nil,
			wantOpened: []string{startedURL}, wantStarts: 1, wantFails: 0, wantStopped: true,
		},
		{
			name:    "a lock held with an address is attached to, and the server left alone",
			replies: []reply{held(deadURL)}, cancelAfterOpens: 1, wantErr: nil,
			wantOpened: []string{deadURL}, wantStarts: 0, wantFails: 0,
		},
		{
			name:    "a lock held without an address waits for it, then attaches",
			replies: []reply{held(""), held(deadURL)}, cancelAfterOpens: 1, wantErr: nil,
			wantOpened: []string{deadURL}, wantStarts: 0, wantFails: 0,
		},
		{
			name:    "an attached server that stops answering and frees the lock is replaced",
			replies: []reply{held(deadURL), free()}, probes: []error{errNoAnswer},
			cancelAfterOpens: 2, wantErr: nil,
			wantOpened: []string{deadURL, startedURL}, wantStarts: 1, wantFails: 0,
			wantStopped: true,
		},
		{
			name:    "an attached server that never answers again gives up after too many restarts",
			replies: []reply{held(deadURL)}, probes: []error{errNoAnswer},
			cancelAfterOpens: 0, wantErr: desk.ErrGaveUp,
			wantOpened: repeatedURLs(deadURL, desk.MaxRestarts+1), wantStarts: 0, wantFails: 1,
			wantFailHas: []string{deadURL},
		},
		{
			name:    "a port another program holds is a message naming the port and the variable",
			replies: []reply{free()}, startErrs: []error{app.PortTakenError{Port: 7777}},
			cancelAfterOpens: 0, wantErr: app.PortTakenError{Port: 7777},
			wantOpened: nil, wantStarts: 0, wantFails: 1,
			wantFailHas: []string{"7777", "CONN_PORT"},
		},
		{
			name:    "an owned server that ends by itself is replaced by a new one",
			replies: []reply{free()}, endServerAfterOpens: 1, cancelAfterOpens: 2, wantErr: nil,
			wantOpened: []string{startedURL, startedURL}, wantStarts: 2, wantFails: 0,
			wantStopped: true,
		},
		{
			name:    "an owned server that keeps ending with an error is given up on, saying why",
			replies: []reply{free()}, startEndedWith: errServing, cancelAfterOpens: 0,
			wantErr:    desk.ErrGaveUp,
			wantOpened: repeatedURLs(deadURL, desk.MaxRestarts+1),
			wantStarts: desk.MaxRestarts + 1, wantFails: 1,
			wantFailHas: []string{"ended with: " + errServing.Error(), deadURL},
		},
		{
			name:    "a folder taken between the look and the start is looked at again",
			replies: []reply{free()}, startErrs: []error{errHeldMeanwhile(), nil},
			cancelAfterOpens: 1, wantErr: nil,
			wantOpened: []string{startedURL}, wantStarts: 1, wantFails: 0, wantStopped: true,
		},
		{
			name:    "a folder taken between the look and the start is attached to when seen",
			replies: []reply{free(), held(deadURL)}, startErrs: []error{errHeldMeanwhile()},
			cancelAfterOpens: 1, wantErr: nil,
			wantOpened: []string{deadURL}, wantStarts: 0, wantFails: 0,
		},
		{
			name:    "answers now and then keep an attached server, however many go missing",
			replies: []reply{held(deadURL)}, cancelAfterProbes: 9, wantErr: nil,
			probes: []error{
				errNoAnswer, errNoAnswer, nil, errNoAnswer, errNoAnswer, nil,
				errNoAnswer, errNoAnswer, nil,
			},
			wantOpened: []string{deadURL}, wantStarts: 0, wantFails: 0,
		},
		{
			name:    "a holder that never says where it listens is given up on after the restarts",
			replies: []reply{held("")}, wantErr: desk.ErrGaveUp,
			wantOpened: nil, wantStarts: 0, wantFails: 1,
		},
		{
			name:    "a lock that cannot be looked at is a message and the end of Run",
			replies: []reply{holderFails(errLockUnreadable)}, wantErr: errLockUnreadable,
			wantOpened: nil, wantStarts: 0, wantFails: 1, wantFailHas: []string{"unreadable"},
		},
		{
			name:    "a lock that cannot be looked at in a wait is a message and the end of Run",
			replies: []reply{held(""), holderFails(errLockUnreadable)}, wantErr: errLockUnreadable,
			wantOpened: nil, wantStarts: 0, wantFails: 1, wantFailHas: []string{"unreadable"},
		},
		{
			name:    "the end of the context while waiting for an address ends Run",
			replies: []reply{held("")}, cancelOnWait: true, wantErr: nil,
			wantOpened: nil, wantStarts: 0, wantFails: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			world := &scenario{
				replies: tt.replies, probes: tt.probes, startErrs: tt.startErrs,
				cancelAfterOpens: tt.cancelAfterOpens, cancelAfterProbes: tt.cancelAfterProbes,
				endServerAfterOpens: tt.endServerAfterOpens, cancelOnWait: tt.cancelOnWait,
				startEndedWith: tt.startEndedWith, env: environment(t), cancel: cancel,
				asked: 0, probed: 0, starts: 0, endServer: nil, opened: nil, pages: nil,
				probeKeys: nil, started: nil, startDone: nil, failed: nil,
			}

			err := runBounded(ctx, t, cancel, world.deps())

			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Run error = %v, want %v", err, tt.wantErr)
			}

			checkWorld(t, world, tt.wantOpened, tt.wantStarts, tt.wantFails, tt.wantFailHas)

			if tt.wantStopped {
				checkStopped(t, world)
			}
		})
	}
}

type slowClock struct {
	elapsed time.Duration
}

func (c *slowClock) after(wait time.Duration) <-chan time.Time {
	c.elapsed += wait

	return instantly(wait)
}

func TestRunGivesUpOnAServerThatHangs(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	maxOpens := 3 * (desk.MaxRestarts + 1)
	world := &scenario{
		replies: []reply{held(deadURL)}, probes: []error{errNoAnswer}, startErrs: nil,
		cancelAfterOpens: maxOpens, cancelAfterProbes: 0, endServerAfterOpens: 0,
		cancelOnWait: false, startEndedWith: nil, env: environment(t), cancel: cancel,
		asked: 0, probed: 0, starts: 0, endServer: nil, opened: nil, pages: nil,
		probeKeys: nil, started: nil, startDone: nil, failed: nil,
	}

	clock := &slowClock{elapsed: 0}
	deps := world.deps()
	deps.After = clock.after
	deps.Probe = func(probeCtx context.Context, url string, key secret.Secret) error {
		clock.elapsed += desk.ProbeTimeout

		return world.probe(probeCtx, url, key)
	}

	err := runBounded(ctx, t, cancel, deps)
	if !errors.Is(err, desk.ErrGaveUp) {
		t.Errorf("Run error = %v after %d opens, want %v", err, len(world.opened), desk.ErrGaveUp)
	}

	checkWorld(t, world, repeatedURLs(deadURL, desk.MaxRestarts+1), 0, 1, []string{deadURL})

	if clock.elapsed <= time.Minute {
		t.Errorf("the restarts took %s on the clock, want more than a minute", clock.elapsed)
	}
}

func runBounded(
	ctx context.Context, t *testing.T, cancel context.CancelFunc, deps desk.Deps,
) error {
	t.Helper()

	result := make(chan error, 1)

	go func() { result <- desk.Run(ctx, deps) }()

	select {
	case err := <-result:
		return err
	case <-time.After(testtime.Scaled(runWait)):
		cancel()
		t.Fatalf("Run did not return within %s", runWait)

		return nil
	}
}

func repeatedURLs(url string, count int) []string {
	urls := make([]string, count)
	for index := range urls {
		urls[index] = url
	}

	return urls
}

func checkWorld(
	t *testing.T, world *scenario, wantOpened []string, wantStarts, wantFails int,
	wantFailHas []string,
) {
	t.Helper()

	if len(world.started) != wantStarts {
		t.Errorf("servers started = %d, want %d", len(world.started), wantStarts)
	}

	if len(world.failed) != wantFails {
		t.Errorf("failures shown = %q, want %d of them", world.failed, wantFails)
	}

	for _, part := range wantFailHas {
		if len(world.failed) == 0 {
			break
		}

		if !strings.Contains(world.failed[0], part) {
			t.Errorf("failure %q does not mention %q", world.failed[0], part)
		}
	}

	checkOpened(t, world, wantOpened)
	checkTheSecretStaysInTheWindow(t, world)
}

func checkTheSecretStaysInTheWindow(t *testing.T, world *scenario) {
	t.Helper()

	startedSoFar := 0

	for index, page := range world.pages {
		key := heldKey()

		if startedSoFar < len(world.started) {
			if world.opened[index] == world.started[startedSoFar].URL {
				key = world.started[startedSoFar].Secret
				startedSoFar++
			}
		}

		if page != desk.PageURL(world.opened[index], key) {
			t.Errorf("page %d was %q, want the address and its secret", index, page)
		}
	}

	for index, key := range world.probeKeys {
		if key != heldKey() {
			t.Errorf("probe %d was not given the holder's secret", index)
		}
	}

	for _, message := range world.failed {
		if strings.Contains(message, "#") {
			t.Errorf("a message names a page address: %s", message)
		}

		if strings.Contains(message, heldKey().String()) {
			t.Errorf("a message names the secret: %s", message)
		}
	}
}

func TestPageURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		key  secret.Secret
		want string
	}{
		{"with a secret", heldKey(), "http://127.0.0.1:7777/#k=" + heldKey().String()},
		{"without one", secret.Secret{}, "http://127.0.0.1:7777"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := desk.PageURL("http://127.0.0.1:7777", tt.key); got != tt.want {
				t.Errorf("PageURL = %q, want %q", got, tt.want)
			}
		})
	}
}

func checkOpened(t *testing.T, world *scenario, wantOpened []string) {
	t.Helper()

	if len(world.opened) != len(wantOpened) {
		t.Fatalf("windows opened on %q, want %q", world.opened, wantOpened)
	}

	startedWanted := countStartedURLs(wantOpened)

	if len(world.started) < startedWanted {
		t.Fatalf("servers started = %d, but %d windows were to open on one",
			len(world.started), startedWanted)
	}

	startedSoFar := 0

	for index, want := range wantOpened {
		if want == startedURL {
			want = world.started[startedSoFar].URL
			startedSoFar++
		}

		if world.opened[index] != want {
			t.Errorf("open %d was %q, want %q", index, world.opened[index], want)
		}
	}
}

func countStartedURLs(urls []string) int {
	count := 0

	for _, url := range urls {
		if url == startedURL {
			count++
		}
	}

	return count
}

func checkStopped(t *testing.T, world *scenario) {
	t.Helper()

	select {
	case <-world.startDone:
	default:
		t.Error("the context Start was given is still live after Run returned")
	}

	for _, server := range world.started {
		select {
		case <-server.Done():
		default:
			t.Errorf("the server on %s was still running when Run returned", server.URL)
		}
	}
}

func TestRunAttachesToARealServer(t *testing.T) {
	t.Parallel()

	env := environment(t)

	ownerCtx, stopOwner := context.WithCancel(t.Context())
	defer stopOwner()

	owner, err := app.Start(ownerCtx, lookupFrom(env), io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		stopOwner()
		<-owner.Done()
	})

	checked := make(chan struct{})
	opened := make(chan string, 1)
	starts := 0
	probes := 0

	deps := desk.Deps{
		Start: func(context.Context) (*app.Server, error) {
			starts++

			return nil, errStartedOnAHeldFolder
		},
		Holder: func() (instance.Holder, bool, error) { return instance.Running(env["CONN_DATA"]) },
		Probe: func(ctx context.Context, url string, key secret.Secret) error {
			probes++
			if probes == 2 {
				defer close(checked)
			}

			return get(ctx, url+"/api/health", key)
		},
		Open: func(url string) { opened <- url },
		Fail: func(message string) { t.Errorf("a window was told: %s", message) },
		After: func(time.Duration) <-chan time.Time {
			if probes < 2 {
				return instantly(0)
			}

			return nil
		},
	}

	ctx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(runWait))
	defer cancel()

	result := make(chan error, 1)

	go func() { result <- desk.Run(ctx, deps) }()

	if page := <-opened; page != desk.PageURL(owner.URL, owner.Secret) {
		t.Errorf("the window opened on %q, want the owner's page with its secret", page)
	}

	<-checked
	cancel()

	err = <-result
	if err != nil {
		t.Errorf("Run error = %v after its context ended, want nil", err)
	}

	if starts != 0 {
		t.Errorf("Start was called %d times on a held folder, want 0", starts)
	}

	err = get(t.Context(), owner.URL+"/", secret.Secret{})
	if err != nil {
		t.Errorf("the owner does not answer after the window went: %v", err)
	}
}

func get(ctx context.Context, url string, key secret.Secret) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("building the request: %w", err)
	}

	if !key.IsZero() {
		request.Header.Set(secret.Header, key.Authorization())
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("asking %s: %w", url, err)
	}

	_ = response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %s", errNotOK, response.Status)
	}

	return nil
}

func environment(t *testing.T) map[string]string {
	t.Helper()

	dist := t.TempDir()

	err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<!doctype html>"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return map[string]string{
		"CONN_PORT": "0", "CONN_DATA": t.TempDir(), "HOME": t.TempDir(), "CONN_DIST": dist,
	}
}

func lookupFrom(env map[string]string) config.LookupFunc {
	return func(key string) (string, bool) {
		value, found := env[key]

		return value, found
	}
}
