// Command conn is Conn: a local dashboard for Claude Code.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/claytoncasey01/conn"
	"github.com/claytoncasey01/conn/internal/app"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/desk"
	"github.com/claytoncasey01/conn/internal/instance"
	"github.com/claytoncasey01/conn/internal/secret"
	"github.com/claytoncasey01/conn/internal/terminal"
)

const signalsBuffered = 2

const maxRecordWait = 2 * time.Second

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

const usage = `usage: conn <command>

commands:
  serve    run the dashboard server on 127.0.0.1:$CONN_PORT (default 7777) for a browser
  stop     end the conn serve running on this data folder ($CONN_DATA, default ~/.config/conn)
  theme    check theme folders, or build the theme gallery's index
  version  print the version of this build
`

func main() {
	os.Exit(realMain(os.Args[1:], os.LookupEnv, os.Stdout, terminal.Is(os.Stdout), os.Stderr))
}

func realMain(
	args []string, lookup config.LookupFunc, stdout io.Writer, stdoutTerminal bool,
	stderr io.Writer,
) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)

		return exitUsage
	}

	switch args[0] {
	case "serve":
		signals := make(chan os.Signal, signalsBuffered)

		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(signals)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		hurry := make(chan struct{})

		go hearSignals(ctx, signals, cancel, hurry)

		return serve(ctx, hurry, lookup, stdout, stdoutTerminal, stderr)
	case "stop":
		return stop(context.Background(), lookup, stdout, stderr)
	case "theme":
		return themeCommand(args[1:], lookup, stdout, stderr)
	case "version", "-v", "--version":
		_, _ = fmt.Fprintf(stdout, "conn %s\n", conn.Version())

		return exitOK
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, usage)

		return exitOK
	}

	_, _ = fmt.Fprintf(stderr, "conn: unknown command %q\n\n%s", args[0], usage)

	return exitUsage
}

func hearSignals(
	ctx context.Context, signals <-chan os.Signal, cancel context.CancelFunc, hurry chan<- struct{},
) {
	select {
	case <-signals:
		cancel()
	case <-ctx.Done():
		return
	}

	<-signals
	close(hurry)
}

func serve(
	ctx context.Context, hurry <-chan struct{}, lookup config.LookupFunc, stdout io.Writer,
	stdoutTerminal bool, stderr io.Writer,
) int {
	dataDir := config.FromEnv(lookup).DataDir
	where := place{stdout: stdout, terminal: stdoutTerminal, dataDir: dataDir}

	running, err := app.Start(ctx, lookup, stderr)
	if errors.Is(err, instance.ErrHeld) {
		return alreadyRunning(ctx, where, stderr)
	}

	if err != nil {
		_, _ = fmt.Fprintf(stderr, "conn: %v\n", err)

		return exitError
	}

	sayWhere(where, "conn listening on", running.URL, running.Secret)

	// Done comes after the folder is let go, so the process never exits while the server holds it.
	select {
	case <-running.Done():
		return serveEnded(running.Err(), stderr)
	case <-hurry:
		return hurried(running, stderr)
	}
}

func hurried(running *app.Server, stderr io.Writer) int {
	timer := time.NewTimer(maxRecordWait)
	defer timer.Stop()

	select {
	case <-running.Recorded():
	case <-running.Done():
	case <-timer.C:
	}

	_, _ = fmt.Fprintln(stderr, "conn: quitting at once at a second signal: the hosted sessions "+
		"still running end as their terminals hang up, and the data folder's lock is left behind")

	return exitError
}

func alreadyRunning(ctx context.Context, where place, stderr io.Writer) int {
	holder, err := app.WaitForHolder(ctx, where.dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "conn: %v\n", err)

		return exitError
	}

	sayWhere(where, "conn is already running on", holder.URL, holder.Secret)

	return exitOK
}

type place struct {
	stdout   io.Writer
	terminal bool
	dataDir  string
}

// The secret is printed only on a terminal: elsewhere the line could be kept or read.
func sayWhere(where place, said, url string, key secret.Secret) {
	if where.terminal {
		_, _ = fmt.Fprintf(where.stdout, "%s %s\n", said, desk.PageURL(url, key))

		return
	}

	_, _ = fmt.Fprintf(where.stdout, "%s %s\n", said, url)

	if key.IsZero() {
		return
	}

	_, _ = fmt.Fprintf(where.stdout, "conn: open %s/#k=<secret>, with the \"secret\" in %s\n",
		url, filepath.Join(where.dataDir, instance.FileName))
}

func serveEnded(err error, stderr io.Writer) int {
	if err == nil {
		return exitOK
	}

	_, _ = fmt.Fprintf(stderr, "conn: %v\n", err)

	return exitError
}
