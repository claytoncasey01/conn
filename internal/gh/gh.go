// Package gh runs the GitHub CLI for Conn, with the account's own sign-in and no token.
package gh

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/run"
)

const (
	timeout         = 30 * time.Second
	maxOutputBytes  = 8 << 20
	maxErrorShown   = 400
	graphqlTimeout  = 60 * time.Second
	maxGraphQLBytes = 32 << 20
	httpClientFirst = 400
	httpClientLast  = 499
)

var httpStatus = regexp.MustCompile(`\(HTTP (\d{3})\)`)

// Exec runs gh with args and answers what it printed.
type Exec func(ctx context.Context, args []string) (string, error)

// Error is a gh call that failed, with what its text says of the failure read once.
type Error struct {
	Message    string
	Status     int
	Overflowed bool
	Err        error
}

// Error is the message Conn shows for the failed call.
func (e *Error) Error() string { return e.Message }

// Unwrap is how the run ended (a *run.Error).
func (e *Error) Unwrap() error { return e.Err }

// ClientError is whether the answer was a client error (HTTP 4xx): a write surely did not happen.
func (e *Error) ClientError() bool {
	return e.Status >= httpClientFirst && e.Status <= httpClientLast
}

// Run runs gh with args, with a time limit and a cap on its output.
func Run(ctx context.Context, args []string) (string, error) {
	result := run.Cmd(ctx, "gh", args, run.Opts{
		Dir: "", Timeout: timeout, MaxOutputBytes: maxOutputBytes, Stdin: "", Env: nil,
	})
	if result.Err == nil {
		return result.Stdout, nil
	}

	return "", errorOf(result)
}

// RunWithInput is Run with input on stdin; a failure returns gh's output, which says why.
func RunWithInput(ctx context.Context, args []string, input string) (string, error) {
	result := run.Cmd(ctx, "gh", args, run.Opts{
		Dir: "", Timeout: timeout, MaxOutputBytes: maxOutputBytes, Stdin: input, Env: nil,
	})
	if result.Err == nil {
		return result.Stdout, nil
	}

	return result.Stdout, errorOf(result)
}

// GraphQL is Run with longer limits; a failed call keeps its output, which holds what resolved.
func GraphQL(ctx context.Context, args []string) (string, error) {
	result := run.Cmd(ctx, "gh", args, run.Opts{
		Dir: "", Timeout: graphqlTimeout, MaxOutputBytes: maxGraphQLBytes, Stdin: "", Env: nil,
	})
	if result.Err == nil {
		return result.Stdout, nil
	}

	return result.Stdout, errorOf(result)
}

// Large is Run with GraphQL's room for output; a failed call keeps its output, as GraphQL does.
func Large(ctx context.Context, args []string) (string, error) {
	result := run.Cmd(ctx, "gh", args, run.Opts{
		Dir: "", Timeout: timeout, MaxOutputBytes: maxGraphQLBytes, Stdin: "", Env: nil,
	})
	if result.Err == nil {
		return result.Stdout, nil
	}

	return result.Stdout, errorOf(result)
}

// Capped is Run with maxOutputBytes as the cap, for a read whose answer is refused past a size.
func Capped(maxOutputBytes int) func(ctx context.Context, args []string) (string, error) {
	if maxOutputBytes <= 0 {
		panic("gh: Capped needs a cap above zero")
	}

	return func(ctx context.Context, args []string) (string, error) {
		result := run.Cmd(ctx, "gh", args, run.Opts{
			Dir: "", Timeout: timeout, MaxOutputBytes: maxOutputBytes, Stdin: "", Env: nil,
		})
		if result.Err == nil {
			return result.Stdout, nil
		}

		return "", errorOf(result)
	}
}

func errorOf(result run.Result) *Error {
	message := Message(result)
	status := 0

	match := httpStatus.FindStringSubmatch(message)
	if match != nil {
		parsed, err := strconv.Atoi(match[1])
		if err == nil {
			status = parsed
		}
	}

	return &Error{
		Message: message, Status: status, Overflowed: result.Overflowed != "", Err: result.Err,
	}
}

// Message is what a failed gh run says: the first line of its stderr, else its own error.
func Message(result run.Result) string {
	message := run.FirstLine(js.Trim(result.Stderr))
	if message == "" {
		message = result.Err.Error()
	}

	return js.Slice(message, maxErrorShown)
}
