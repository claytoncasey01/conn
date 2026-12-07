package run

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"syscall"
)

// LinesOpts bound a run whose output is read a line at a time.
type LinesOpts struct {
	MaxLineBytes   int
	MaxStderrBytes int
}

// Lines runs name until it or ctx ends, handing onLine each line it prints, over-long ones skipped.
func Lines(
	ctx context.Context, name string, args []string, opts LinesOpts, onLine func(line []byte),
) Result {
	if opts.MaxLineBytes <= 0 || opts.MaxStderrBytes <= 0 {
		panic("run: Lines needs a positive line limit and error-output limit")
	}

	stdout := &lineWriter{
		maxBytes: opts.MaxLineBytes, line: make([]byte, 0, opts.MaxLineBytes), skipping: false,
		onLine: onLine,
	}
	stderr := &kept{text: strings.Builder{}, maxBytes: opts.MaxStderrBytes}

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = waitDelay
	cmd.Stdin = nil
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()

	stdout.flush()

	return describe(name, args, ending{
		err: err, limitHit: ctx.Err() != nil, overflowed: "", stdout: "", stderr: stderr.String(),
	})
}

// exec writes a stream from one goroutine, so a writer needs no lock.
type lineWriter struct {
	maxBytes int
	line     []byte
	skipping bool
	onLine   func(line []byte)
}

func (w *lineWriter) Write(chunk []byte) (int, error) {
	written := len(chunk)

	for len(chunk) > 0 {
		end := bytes.IndexByte(chunk, '\n')
		if end < 0 {
			w.add(chunk)

			break
		}

		w.add(chunk[:end])
		w.finish()

		chunk = chunk[end+1:]
	}

	return written, nil
}

func (w *lineWriter) add(part []byte) {
	if w.skipping {
		return
	}

	if len(w.line)+len(part) > w.maxBytes {
		w.skipping, w.line = true, w.line[:0]

		return
	}

	w.line = append(w.line, part...)
}

func (w *lineWriter) finish() {
	if !w.skipping {
		w.onLine(w.line)
	}

	w.skipping, w.line = false, w.line[:0]
}

func (w *lineWriter) flush() {
	if len(w.line) > 0 {
		w.finish()
	}
}

type kept struct {
	text     strings.Builder
	maxBytes int
}

func (k *kept) Write(chunk []byte) (int, error) {
	room := max(k.maxBytes-k.text.Len(), 0)
	k.text.Write(chunk[:min(len(chunk), room)])

	return len(chunk), nil
}

func (k *kept) String() string { return k.text.String() }
