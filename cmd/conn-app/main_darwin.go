// Command conn-app is Conn as a macOS app: a window on the Conn server, kept in the Dock.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/shellenv"
)

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
)

const (
	printEnvFlag = "--print-env"

	defaultShell = "/bin/zsh"
)

// The environment is read through functions because it changes while the program runs.
type process struct {
	lookup     config.LookupFunc
	environ    func() []string
	executable func() (string, error)
	stdout     io.Writer
	stderr     io.Writer
	splash     string
}

func main() {
	os.Exit(realMain(os.Args, process{
		lookup:     os.LookupEnv,
		environ:    os.Environ,
		executable: os.Executable,
		stdout:     os.Stdout,
		stderr:     os.Stderr,
		splash:     splashFile,
	}))
}

// --print-env is answered before any window code: the login shell runs this program for it.
func realMain(args []string, proc process) int {
	if printEnvAsked(args) {
		return printEnv(proc)
	}

	return run(proc)
}

func printEnvAsked(args []string) bool {
	if len(args) <= 1 {
		return false
	}

	return args[1] == printEnvFlag
}

func printEnv(proc process) int {
	err := shellenv.Print(proc.stdout, proc.environ())
	if err != nil {
		_, _ = fmt.Fprintf(proc.stderr, "conn-app: %v\n", err)

		return exitError
	}

	return exitOK
}

// The variables are set on the main thread, where Cocoa reads them, so setenv does not race.
func loadEnvironment(ctx context.Context, proc process) error {
	shell, _ := proc.lookup("SHELL")
	if shell == "" {
		shell = defaultShell
	}

	exe, err := proc.executable()
	if err != nil {
		return fmt.Errorf("finding this program to run in the login shell: %w", err)
	}

	environ, loadErr := shellenv.Load(ctx, shell, exe, proc.environ())

	// A quit ends ctx: set nothing, since the main thread InvokeSync waits for may wait on this.
	if ctx.Err() != nil {
		return fmt.Errorf("reading the login shell's environment: %w", ctx.Err())
	}

	var setErr error

	application.InvokeSync(func() { setErr = setEnvironment(environ) })

	return errors.Join(loadErr, setErr)
}

func setEnvironment(environ []string) error {
	var problems []error

	for _, entry := range environ {
		name, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}

		err := os.Setenv(name, value)
		if err != nil {
			problems = append(problems, fmt.Errorf("setting %s: %w", name, err))
		}
	}

	return errors.Join(problems...)
}
