package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/claytoncasey01/conn/internal/app"
	"github.com/claytoncasey01/conn/internal/desk"
)

const (
	appName = "Conn"

	windowWidth     = 1280
	windowHeight    = 820
	minWindowWidth  = 720
	minWindowHeight = 480

	environmentTitle = "Conn is using the app's own environment"

	deskStopTimeout = app.QuitTimeout + deskStopMargin
	deskStopMargin  = time.Second
)

type shell struct {
	app    *application.App
	window *application.WebviewWindow
	proc   process

	// It is written by desk.Run's goroutine and read on the main thread when a link is followed.
	shown atomic.Pointer[string]

	stopDesk context.CancelFunc
	deskDone chan struct{}

	updateItem *application.MenuItem
	updateAsks chan struct{}
}

// On macOS a quit ends the process from inside Wails, so the wait for desk.Run is in OnShutdown.
func run(proc process) int {
	deskCtx, stopDesk := context.WithCancel(context.Background())
	defer stopDesk()

	opened := &shell{
		app: nil, window: nil, proc: proc, shown: atomic.Pointer[string]{},
		stopDesk: stopDesk, deskDone: make(chan struct{}),
		updateItem: nil, updateAsks: make(chan struct{}, 1),
	}

	err := opened.installLinks()
	if err != nil {
		_, _ = fmt.Fprintf(proc.stderr, "conn-app: %v\n", err)
	}

	opened.app = application.New(application.Options{
		Name:        appName,
		Description: "A local dashboard for Claude Code",
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
			ActivationPolicy: application.ActivationPolicyRegular,
		},
		Logger:     wailsLogger(proc.stderr),
		LogLevel:   slog.LevelWarn,
		OnShutdown: opened.waitForDesk,
	})

	opened.window = opened.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     appName,
		Width:     windowWidth,
		Height:    windowHeight,
		MinWidth:  minWindowWidth,
		MinHeight: minWindowHeight,
		HTML:      splashPage(proc.splash, desk.SplashText("")),
	})

	opened.keepInDock()
	bar := appMenu(opened.app, opened.updateAsks)
	opened.updateItem = bar.updateItem
	opened.app.Menu.Set(bar.menu)
	opened.startDeskWhenReady(deskCtx)

	err = opened.app.Run()
	if err != nil {
		_, _ = fmt.Fprintf(proc.stderr, "conn-app: %v\n", err)

		return exitError
	}

	return exitOK
}

func wailsLogger(stderr io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{
		AddSource:   false,
		Level:       slog.LevelWarn,
		ReplaceAttr: nil,
	}))
}

func (s *shell) keepInDock() {
	s.window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		s.windowClosing(func() { s.window.Hide() }, event.Cancel)
	})

	s.app.Event.OnApplicationEvent(
		events.Mac.ApplicationShouldHandleReopen,
		func(*application.ApplicationEvent) { s.showWindow() })
}

// App Show must run on the main thread, so showWindow must not: InvokeSync waits for it.
func (s *shell) showWindow() {
	application.InvokeSync(s.app.Show)
	s.window.Show()
	s.window.Focus()
}

func (s *shell) windowClosing(hide, cancelClose func()) {
	hide()
	cancelClose()
}

// A dialog asked for before the app has started is never shown, so this waits for it.
func (s *shell) startDeskWhenReady(ctx context.Context) {
	s.app.Event.OnApplicationEvent(
		events.Common.ApplicationStarted,
		func(*application.ApplicationEvent) {
			err := application.InvokeSyncWithError(s.installNotify)
			if err != nil {
				_, _ = fmt.Fprintf(s.proc.stderr, "conn-app: %v\n", err)
			}

			// After the notifications, whose origin check the icon's handler uses.
			err = application.InvokeSyncWithError(s.installIcon)
			if err != nil {
				_, _ = fmt.Fprintf(s.proc.stderr, "conn-app: %v\n", err)
			}

			// After the notifications, whose origin check it uses.
			err = application.InvokeSyncWithError(s.installTransparency)
			if err != nil {
				_, _ = fmt.Fprintf(s.proc.stderr, "conn-app: %v\n", err)
			}

			go s.runDesk(ctx)
		})
}

// The environment is set before desk.Run and the update check, so both inherit the shell's.
func (s *shell) runDesk(ctx context.Context) {
	defer close(s.deskDone)

	loadErr := loadEnvironment(ctx, s.proc)

	if ctx.Err() != nil {
		return
	}

	if loadErr != nil {
		s.tellEnvironmentFailed(loadErr.Error())
	}

	go s.runUpdates(ctx, s.proc.lookup)

	err := desk.Run(ctx, s.deps(s.proc.lookup, s.proc.stderr))
	if err != nil {
		_, _ = fmt.Fprintf(s.proc.stderr, "conn-app: %v\n", err)
	}
}

// The dialog runs on its own goroutine: Wails' Show returns only once it is dismissed.
func (s *shell) tellEnvironmentFailed(reason string) {
	notice := desk.Notice(reason)

	_, _ = fmt.Fprintf(s.proc.stderr, "conn-app: %s\n", notice)

	s.window.SetHTML(splashPage(s.proc.splash, desk.SplashText(reason)))

	dialog := s.app.Dialog.Warning().SetTitle(environmentTitle).SetMessage(notice)
	dialog.AddButton("OK").SetAsDefault()

	go dialog.Show()
}

// A server it attached to is left running: desk.Run never stops one.
func (s *shell) waitForDesk() {
	s.stopDesk()

	select {
	case <-s.deskDone:
	case <-time.After(deskStopTimeout):
	}
}
