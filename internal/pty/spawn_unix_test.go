//go:build unix

package pty_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	helperFds      = "fds"
	helperPerm     = "perm"
	helperJob      = "job"
	helperReady    = "ready"
	helperRawSpawn = "raw-spawn"
	helperRawWalk  = "raw-walk"
)

const rawDescriptorLowest = 200

const maxDescriptorsScan = 1024

const maxReads = 1024

// TestHelperProcess is not a test: helperArgs starts it as a small program on a terminal.
func TestHelperProcess(t *testing.T) {
	t.Parallel()

	mode := helperMode(os.Args)
	if mode == "" {
		return
	}

	if mode == helperFds {
		printTerminalDescriptors()
	}

	if mode == helperPerm {
		printTerminalPermissions()
	}

	if mode == helperJob {
		runForegroundJob()
	}

	if mode == helperReady {
		_, _ = fmt.Fprintln(os.Stdout, "ready")
	}

	if mode == helperRawSpawn {
		spawnBesideARawDescriptor(t)
	}

	if mode == helperRawWalk {
		walkBesideARawDescriptor(t)
	}

	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')

	os.Exit(0)
}

func runForegroundJob() {
	executable, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}

	job := exec.CommandContext(context.Background(), executable, "-test.run=^TestHelperProcess$",
		"--", helperReady)
	job.Stdin, job.Stdout, job.Stderr = os.Stdin, os.Stdout, os.Stderr
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Foreground: true, Ctty: 0}

	_ = job.Run()

	os.Exit(0)
}

func helperMode(args []string) string {
	for index, arg := range args {
		if arg != "--" {
			continue
		}

		if index+1 < len(args) {
			return args[index+1]
		}
	}

	return ""
}

func printTerminalDescriptors() {
	count := 0

	for descriptor := 3; descriptor < maxDescriptorsScan; descriptor++ {
		var status unix.Stat_t

		err := unix.Fstat(descriptor, &status)
		if err != nil {
			continue
		}

		if status.Mode&unix.S_IFMT == unix.S_IFCHR {
			count++
		}
	}

	_, _ = fmt.Fprintf(os.Stdout, "terminal descriptors: %d\n", count)
}

func printTerminalPermissions() {
	var status unix.Stat_t

	err := unix.Fstat(0, &status)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stdout, "terminal permissions: unknown")

		return
	}

	_, _ = fmt.Fprintf(os.Stdout, "terminal permissions: %04o\n", status.Mode&0o7777)
}

func newRealHost(t *testing.T) *pty.Host {
	t.Helper()

	limits := pty.DefaultLimits()
	limits.StopGrace = testGrace
	host := pty.NewHost(pty.Config{Spawner: pty.Spawn, Limits: limits})

	t.Cleanup(func() { _ = host.StopAll(context.WithoutCancel(t.Context())) })

	return host
}

func startReal(t *testing.T, host *pty.Host, argv, env []string) pty.ID {
	t.Helper()

	sessionID, err := host.Start(t.Context(), pty.Spec{
		Argv: argv, Dir: t.TempDir(), Env: env, Name: "real",
	})
	if errors.Is(err, pty.ErrUnsupported) {
		t.Skip("terminals are not supported here")
	}

	if err != nil {
		t.Fatal(err)
	}

	return sessionID
}

func shell(script string) []string { return []string{"/bin/sh", "-c", script} }

const endMarker = "all printed"

// untilRead waits for input after the script, as macOS drops a leader's unread output on exit.
func untilRead(script string) []string {
	return shell(script + "; echo '" + endMarker + "'; read line")
}

func outputThrough(t *testing.T, host *pty.Host, sessionID pty.ID) string {
	t.Helper()

	waitForOutput(t, host, sessionID, regexp.MustCompile(endMarker))

	viewer, err := host.Subscribe(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()

	return string(viewer.Replay)
}

func waitForOutput(
	t *testing.T, host *pty.Host, sessionID pty.ID, pattern *regexp.Regexp,
) []string {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(waitLimit))

	for time.Now().Before(deadline) {
		viewer, err := host.Subscribe(sessionID)
		if err != nil {
			t.Fatal(err)
		}

		match := pattern.FindStringSubmatch(string(viewer.Replay))
		viewer.Close()

		if match != nil {
			return match
		}

		time.Sleep(waitPoll)
	}

	t.Fatalf("the program never printed %s", pattern)

	return nil
}

func TestRealExitCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		script string
		want   int
	}{
		{"success", "exit 0", 0},
		{"failure", "exit 3", 3},
		{"killed by a signal", "kill -KILL $$", 128 + int(unix.SIGKILL)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			host := newRealHost(t)
			sessionID := startReal(t, host, shell(tt.script), nil)

			entry := waitEnded(t, host, sessionID)
			if *entry.ExitCode != tt.want {
				t.Fatalf("ExitCode = %d, want %d", *entry.ExitCode, tt.want)
			}
		})
	}
}

func TestRealOutputAndInputPassThroughTheTerminal(t *testing.T) {
	t.Parallel()

	host := newRealHost(t)
	sessionID := startReal(t, host, untilRead("echo ready; read line; echo \"got $line\""), nil)

	waitForOutput(t, host, sessionID, regexp.MustCompile(`ready`))

	err := host.Write(sessionID, []byte("hello\r"))
	if err != nil {
		t.Fatal(err)
	}

	output := outputThrough(t, host, sessionID)
	if !strings.Contains(output, "got hello") {
		t.Fatal("the program did not print the input it read")
	}
}

func TestRealResizeIsSeenByTheProgram(t *testing.T) {
	t.Parallel()

	host := newRealHost(t)
	sessionID := startReal(t, host, untilRead("stty size; read line; stty size"), nil)

	first := waitForOutput(t, host, sessionID, regexp.MustCompile(`(\d+) (\d+)`))
	if first[0] != "24 80" {
		t.Fatal("the first size the program saw was not 24 rows by 80 columns")
	}

	err := host.Resize(sessionID, 132, 43)
	if err != nil {
		t.Fatal(err)
	}

	err = host.Write(sessionID, []byte("\r"))
	if err != nil {
		t.Fatal(err)
	}

	output := outputThrough(t, host, sessionID)
	if !strings.Contains(output, "43 132") {
		t.Fatal("the program did not see the new size of 43 rows by 132 columns")
	}
}

// Never print an environment read: a failure would copy the parent's secrets into the log.
func TestRealEnvironmentHoldsNothingOfConnCmuxOrTheParent(t *testing.T) {
	t.Parallel()

	host := newRealHost(t)
	env := []string{
		"KEEP=kept", "CONN_DATA=/data", "CONN_SECRET=hunter2", "conn_port=1",
		"CMUX_SOCKET_PATH=/tmp/cmux", "Cmux_Surface=2", "TERM=xterm-ghostty",
		"COLORTERM=24bit", "TERM_PROGRAM=ghostty", "GHOSTTY_RESOURCES_DIR=/g", "TMUX=/t,1,0",
		"CLAUDECODE=1", "CLAUDE_CODE_MESSAGING_TOKEN=secret", "CLAUDE_CODE_SESSION_ID=u",
		"ANTHROPIC_API_KEY=kept-key", "AI_AGENT=claude-code_2_agent",
		"__CFBundleIdentifier=com.mitchellh.ghostty",
	}
	sessionID := startReal(t, host, untilRead("/usr/bin/env"), env)

	output := outputThrough(t, host, sessionID)

	// Named here as well as in the tables, so a table that loses one is caught.
	for _, name := range []string{"AI_AGENT", "__CFBundleIdentifier", "TERM_PROGRAM", "TMUX"} {
		if strings.Contains(output, name+"=") {
			t.Errorf("the child's environment holds %s", name)
		}
	}

	denied := map[string]bool{}

	for _, name := range pty.DeniedNames() {
		denied[name] = true
	}

	for line := range strings.SplitSeq(output, "\r\n") {
		name, _, _ := strings.Cut(line, "=")
		upper := strings.ToUpper(name)

		if denied[upper] {
			t.Errorf("the child's environment holds a variable named %q", name)
		}

		for _, prefix := range pty.DeniedPrefixes() {
			if strings.HasPrefix(upper, prefix) {
				t.Errorf("the child's environment holds a variable named %q", name)
			}
		}
	}

	wants := []string{
		"KEEP=kept", "ANTHROPIC_API_KEY=kept-key", "TERM=xterm-256color", "COLORTERM=truecolor",
	}
	for _, want := range wants {
		if !strings.Contains(output, want+"\r\n") {
			t.Errorf("the child's environment lacks %q", want)
		}
	}
}

func TestRealNoEnvironmentIsNotTheParents(t *testing.T) {
	t.Parallel()

	home, found := os.LookupEnv("HOME")
	if !found {
		t.Skip("HOME is not set, so there is nothing to tell apart")
	}

	host := newRealHost(t)
	sessionID := startReal(t, host, untilRead("/usr/bin/env"), nil)

	output := outputThrough(t, host, sessionID)
	if strings.Contains(output, "HOME="+home) {
		t.Fatal("a nil environment gave the child the parent's HOME")
	}
}

func TestSpawnAloneNeverPassesTheParentsEnvironment(t *testing.T) {
	t.Parallel()

	home, found := os.LookupEnv("HOME")
	if !found {
		t.Skip("HOME is not set, so there is nothing to tell apart")
	}

	process, err := pty.Spawn(pty.Spec{
		Argv: untilRead("/usr/bin/env"), Dir: t.TempDir(), Env: nil, Name: "spawn",
	})
	if errors.Is(err, pty.ErrUnsupported) {
		t.Skip("terminals are not supported here")
	}

	if err != nil {
		t.Fatal(err)
	}

	output := readThrough(t, process)
	if strings.Contains(output, "HOME="+home) {
		t.Fatal("Spawn with a nil environment gave the child the parent's HOME")
	}

	if !strings.Contains(output, "TERM=xterm-256color") {
		t.Fatal("Spawn did not give the child its terminal type")
	}
}

func readThrough(t *testing.T, process pty.Process) string {
	t.Helper()

	defer func() {
		_ = process.Kill()
		_ = process.Close()
		process.Wait()
	}()

	var output []byte

	buffer := make([]byte, pty.ReadBufferBytes)

	for range maxReads {
		count, err := process.Read(buffer)
		output = append(output, buffer[:count]...)

		if strings.Contains(string(output), endMarker) {
			return string(output)
		}

		if err != nil {
			t.Fatal("the program ended before it printed everything")
		}
	}

	t.Fatal("the program never printed everything")

	return ""
}

func TestRealSpawnStartsAnEnvironmentAtTheLimit(t *testing.T) {
	t.Parallel()

	host := newRealHost(t)
	count := 4096 - pty.ReplacedCount()
	env := make([]string, 0, count)

	for index := range count {
		env = append(env, "V"+strconv.Itoa(index)+"=1")
	}

	startReal(t, host, shell("exit 0"), env)
}

func TestRealDescriptorsAreCloseOnExec(t *testing.T) {
	t.Parallel()

	host := newRealHost(t)
	sessionID := startReal(t, host, helperArgs(t, helperFds), nil)

	match := waitForOutput(t, host, sessionID, regexp.MustCompile(`terminal descriptors: (\d+)`))
	if match[1] != "0" {
		t.Fatalf("the child inherited %s terminals beyond stdin, stdout and stderr", match[1])
	}
}

func TestRealTerminalIsTheOwnersOnly(t *testing.T) {
	t.Parallel()

	host := newRealHost(t)
	sessionID := startReal(t, host, helperArgs(t, helperPerm), nil)

	permissions := regexp.MustCompile(`terminal permissions: ([0-7]{4})`)

	match := waitForOutput(t, host, sessionID, permissions)
	if match[1] != "0600" {
		t.Fatalf("the terminal's permissions are %s, want 0600", match[1])
	}
}

// The baseline is taken after the spawn's sweep: os/exec passes on descriptors left inheritable.
func TestRealNonGoChildHoldsOnlyItsTerminal(t *testing.T) {
	t.Parallel()

	err := pty.MarkCloseOnExec()
	if err != nil {
		t.Fatal(err)
	}

	baseline, err := exec.CommandContext(t.Context(), "/bin/ls", "-1", "/dev/fd").Output()
	if err != nil {
		t.Fatal(err)
	}

	host := newRealHost(t)
	sessionID := startReal(t, host, untilRead("/bin/ls -1 /dev/fd"), nil)

	output := outputThrough(t, host, sessionID)
	listing, _, _ := strings.Cut(output, endMarker)

	got := strings.Fields(listing)

	want := strings.Fields(string(baseline))
	if !slices.Equal(got, want) {
		// Counts only: what a program printed is never copied into the test log.
		t.Fatalf("ls in the session listed %d descriptors, want the %d it lists with stdio alone",
			len(got), len(want))
	}
}

func TestRealGroupOfALeaderThatExitsIsGone(t *testing.T) {
	t.Parallel()

	host := newRealHost(t)
	sessionID := startReal(t, host,
		shell("trap '' HUP TERM; (trap '' HUP TERM; exec /bin/sleep 30) & exit 0"), nil)

	entry := waitEnded(t, host, sessionID)

	waitGone(t, -entry.PID)
}

func TestRealStopKillsTheWholeGroup(t *testing.T) {
	t.Parallel()

	// Each grandchild ignores SIGTERM and SIGHUP; exec keeps an ignored signal ignored.
	grandchildren := "(trap '' TERM HUP; exec sleep 600) & echo \"pid $!\"; " +
		"(trap '' TERM HUP; exec sleep 600) & echo \"pid $!\"; "

	tests := []struct {
		name   string
		script string
	}{
		{"the leader ignores the polite stop too", "trap '' TERM HUP; " + grandchildren + "wait"},
		{"the leader obeys it and leaves the rest", grandchildren + "wait"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			host := newRealHost(t)
			sessionID := startReal(t, host, shell(tt.script), nil)
			pids := grandchildPIDs(t, host, sessionID)

			err := host.Stop(t.Context(), sessionID)
			if err != nil {
				t.Fatal(err)
			}

			entry, _ := info(t, host, sessionID)
			if entry.ExitCode == nil {
				t.Fatal("Stop returned before the leader ended")
			}

			for _, pid := range append(pids, entry.PID) {
				waitGone(t, pid)
			}
		})
	}
}

func grandchildPIDs(t *testing.T, host *pty.Host, sessionID pty.ID) []int {
	t.Helper()

	match := waitForOutput(t, host, sessionID, regexp.MustCompile(`pid (\d+)\r\npid (\d+)\r\n`))

	pids := make([]int, 0, len(match)-1)

	for _, text := range match[1:] {
		pid, err := strconv.Atoi(text)
		if err != nil {
			t.Fatal(err)
		}

		pids = append(pids, pid)
	}

	return pids
}

// waitGone waits until no process has pid (negative: is in group -pid); init may keep a zombie.
func waitGone(t *testing.T, pid int) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(waitLimit))

	for time.Now().Before(deadline) {
		err := unix.Kill(pid, 0)
		if errors.Is(err, unix.ESRCH) {
			return
		}

		time.Sleep(waitPoll)
	}

	_ = unix.Kill(pid, unix.SIGKILL)

	t.Fatalf("process %d survived the stop", pid)
}

func helperArgs(t *testing.T, mode string) []string {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return []string{executable, "-test.run=^TestHelperProcess$", "--", mode}
}

func TestRealCheckedWriteNeedsTheProgramInTheForeground(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		argv    []string
		wantErr error
	}{
		{
			"the program itself", shell("stty raw -echo; echo ready; sleep 10"),
			pty.ErrScreenChanged,
		},
		{"the program reading a line", shell("echo ready; read line"), pty.ErrLineMode},
		{"a job it started", nil, pty.ErrNotForeground},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			argv := tt.argv
			if argv == nil {
				argv = helperArgs(t, helperJob)
			}

			host := newRealHost(t)
			sessionID := startReal(t, host, argv, []string{"PATH=/usr/bin:/bin"})
			waitForOutput(t, host, sessionID, regexp.MustCompile("ready"))

			never := func([]string) bool { return false }
			deadline := time.Now().Add(testtime.Scaled(waitLimit))

			var err error

			for time.Now().Before(deadline) {
				_, mark, readErr := host.ScreenLines(sessionID, readScreenLines)
				if readErr != nil {
					t.Fatal(readErr)
				}

				_, err = host.WriteIfStill(sessionID, mark, readScreenLines, never, []byte("\n"))
				if errors.Is(err, tt.wantErr) {
					return
				}

				time.Sleep(waitPoll)
			}

			t.Fatalf("WriteIfStill = %v, want %v", err, tt.wantErr)
		})
	}
}

func TestRealChildGetsNoDescriptorOpenedWithoutCloseOnExec(t *testing.T) {
	t.Parallel()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	helper := exec.CommandContext(t.Context(), executable, "-test.run=^TestHelperProcess$",
		"--", helperRawSpawn)

	output, err := helper.Output()
	if err != nil {
		t.Fatalf("the helper failed: %v", err)
	}

	if !strings.Contains(string(output), "raw descriptor: absent") {
		t.Fatalf("the program inherited the raw descriptor, or the helper said nothing: %q",
			strings.TrimSpace(string(output)))
	}
}

func spawnBesideARawDescriptor(t *testing.T) {
	t.Helper()

	opened, err := unix.Open(os.DevNull, unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	descriptor, err := unix.FcntlInt(uintptr(opened), unix.F_DUPFD, rawDescriptorLowest)
	if err != nil {
		t.Fatal(err)
	}

	host := newRealHost(t)
	look := fmt.Sprintf("if [ -e /dev/fd/%d ]; then echo 'raw descriptor: 'inherited; "+
		"else echo 'raw descriptor: 'absent; fi", descriptor)
	sessionID := startReal(t, host, untilRead(look), nil)

	match := waitForOutput(t, host, sessionID, regexp.MustCompile(`raw descriptor: (\w+)`))
	_, _ = fmt.Fprintf(os.Stdout, "raw descriptor: %s\n", match[1])
}

func TestTheWalkMarksADescriptorOpenedWithoutCloseOnExec(t *testing.T) {
	t.Parallel()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	helper := exec.CommandContext(t.Context(), executable, "-test.run=^TestHelperProcess$",
		"--", helperRawWalk)

	output, err := helper.Output()
	if err != nil {
		t.Fatalf("the helper failed: %v", err)
	}

	if !strings.Contains(string(output), "raw descriptor: close-on-exec") {
		t.Fatalf("the walk left the raw descriptor to be inherited: %q",
			strings.TrimSpace(string(output)))
	}
}

func walkBesideARawDescriptor(t *testing.T) {
	t.Helper()

	opened, err := unix.Open(os.DevNull, unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	descriptor, err := unix.FcntlInt(uintptr(opened), unix.F_DUPFD, rawDescriptorLowest)
	if err != nil {
		t.Fatal(err)
	}

	err = pty.SweepWithoutListing()
	if err != nil {
		t.Fatal(err)
	}

	flags, err := unix.FcntlInt(uintptr(descriptor), unix.F_GETFD, 0)
	if err != nil {
		t.Fatal(err)
	}

	said := "inherited"
	if flags&unix.FD_CLOEXEC != 0 {
		said = "close-on-exec"
	}

	_, _ = fmt.Fprintf(os.Stdout, "raw descriptor: %s\n", said)
}
