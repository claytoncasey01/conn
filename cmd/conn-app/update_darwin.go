package main

import (
	"context"
	"fmt"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/claytoncasey01/conn"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/desk"
	"github.com/claytoncasey01/conn/internal/update"
)

// A full queue means the screen is stuck: a further result is dropped, not waited for.
const maxUpdateEvents = 4

// It runs after the login shell's environment is set: the check reads the proxy variables once.
func (s *shell) runUpdates(ctx context.Context, lookup config.LookupFunc) {
	check, _ := lookup(update.CheckVariable)
	if !update.Enabled(check) {
		application.InvokeSync(func() { s.updateItem.SetHidden(true) })

		return
	}

	raw, _ := lookup(update.BaseVariable)
	base := update.BaseFrom(raw)
	client := update.NewClient()
	current := conn.Version()
	events := make(chan update.Event, maxUpdateEvents)

	go s.tellUpdates(ctx, events, current)

	update.Run(ctx, update.Deps{
		Current: current,
		Fetch: func(ctx context.Context) (string, error) {
			return update.Latest(ctx, client, base)
		},
		AppAttached: func(ctx context.Context, tag string) (bool, error) {
			return update.AppAttached(ctx, client, base, tag)
		},
		After: time.After,
		Asked: s.updateAsks,
		Report: func(event update.Event) {
			select {
			case events <- event:
			default:
			}
		},
	})
}

func (s *shell) tellUpdates(ctx context.Context, events <-chan update.Event, current string) {
	for {
		// A done context wins over an outcome queued at the same moment, as in update.Run.
		if ctx.Err() != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case event := <-events:
			s.tellUpdate(ctx, event, current)
		}
	}
}

// Wails v3.1.0 Show returns before the dialog is dismissed, so dialogs keep the outcomes' order.
func (s *shell) tellUpdate(ctx context.Context, event update.Event, current string) {
	if ctx.Err() != nil {
		return
	}

	notice := update.Tell(event, current)

	if notice.Note != "" {
		_, _ = fmt.Fprintf(s.proc.stderr, "conn-app: %s\n", notice.Note)
	}

	if notice.Label != "" {
		if ctx.Err() != nil {
			return
		}

		application.InvokeSync(func() { s.updateItem.SetLabel(notice.Label) })
	}

	dialog := s.updateDialog(notice, event.Result.Latest)
	if dialog == nil {
		return
	}

	if ctx.Err() != nil {
		return
	}

	dialog.Show()
}

func (s *shell) updateDialog(notice update.Notice, latest string) *application.MessageDialog {
	switch notice.Dialog {
	case update.DialogNone:
		return nil
	case update.DialogOffer:
		dialog := s.app.Dialog.Info().SetTitle(notice.Title).SetMessage(notice.Message)
		dialog.AddButton(update.ButtonLater).SetAsCancel()
		dialog.AddButton(update.ButtonNotes).OnClick(func() {
			s.openReleaseNotes(latest)
		})
		dialog.AddButton(update.ButtonCopy).SetAsDefault().OnClick(func() {
			s.copyCommand()
		})

		return dialog
	case update.DialogInfo:
		dialog := s.app.Dialog.Info().SetTitle(notice.Title).SetMessage(notice.Message)
		dialog.AddButton(update.ButtonOK).SetAsDefault()

		return dialog
	case update.DialogWarning:
		dialog := s.app.Dialog.Warning().SetTitle(notice.Title).SetMessage(notice.Message)
		dialog.AddButton(update.ButtonOK).SetAsDefault()

		return dialog
	}

	panic("updateDialog: a Dialog this switch does not know")
}

// The address is built from ReleasesURL and the tag alone.
func (s *shell) openReleaseNotes(tag string) {
	link := update.ReleaseNotesURL(tag)

	if desk.LinkTarget(link, s.shownURL()) != desk.LinkBrowser {
		_, _ = fmt.Fprintf(
			s.proc.stderr, "conn-app: the release notes are not a web page: %s\n", link,
		)

		return
	}

	s.openInBrowser(link)
}

func (s *shell) copyCommand() {
	if !s.app.Clipboard.SetText(update.Command) {
		_, _ = fmt.Fprintln(s.proc.stderr, "conn-app: could not put the command on the clipboard")
	}
}
