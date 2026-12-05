package update

import (
	"context"
	"errors"
	"strings"
)

const (
	// CheckVariable is the environment variable that switches the check off (see Enabled).
	CheckVariable = "CONN_UPDATE_CHECK"

	// BaseVariable is the environment variable that replaces ReleasesURL, for a test server.
	BaseVariable = "CONN_UPDATE_BASE"

	// MenuLabel is the app menu item that checks at once.
	MenuLabel = "Check for Updates…"

	// ButtonCopy puts Command on the clipboard.
	ButtonCopy = "Copy Command"
	// ButtonNotes opens the release's page in the browser.
	ButtonNotes = "Release Notes"
	// ButtonLater closes the offer.
	ButtonLater = "Later"
	// ButtonOK closes an answer.
	ButtonOK = "OK"
)

// Dialog is which dialog the app shows for a check.
type Dialog int

const (
	// DialogNone shows nothing.
	DialogNone Dialog = iota
	// DialogOffer is the update offer, with the Copy Command, Release Notes and Later buttons.
	DialogOffer
	// DialogInfo is an answer with one OK button.
	DialogInfo
	// DialogWarning is a failed check, with one OK button.
	DialogWarning
)

// Notice is everything the app says about one check.
type Notice struct {
	Dialog  Dialog
	Title   string
	Message string
	Note    string
	Label   string
}

type failureRow struct {
	err    error
	reason string
}

const defaultFailureReason = "The check failed for an unexpected reason."

// The reason is fixed text, never the error's own, so nothing the server sent reaches the screen.
func failureReasons() []failureRow {
	const noRelease = "GitHub's answer did not name a release."

	return []failureRow{
		{context.DeadlineExceeded, "GitHub did not answer in time."},
		{errRequest, "Could not reach GitHub."},
		{errBadBase, "The releases address in " + BaseVariable + " is not usable."},
		{errStatus, noRelease},
		{errNoRedirect, noRelease},
		{errBadLocation, noRelease},
		{errNotVersion, noRelease},
		{errTagTooLong, noRelease},
		{errAppStatus, "GitHub's answer did not say whether the release's app is ready."},
	}
}

func failureReason(err error) string {
	for _, row := range failureReasons() {
		if errors.Is(err, row.err) {
			return row.reason
		}
	}

	return defaultFailureReason
}

func availableLabel(latest string) string {
	return "Update Available: " + releaseTag(latest) + "…"
}

func offerTitle(latest string) string {
	return "Conn " + releaseTag(latest) + " is available"
}

func offerMessage(current, latest string) string {
	return availableSentence(current, latest) + ". " +
		"To update, quit Conn first, because the installer will not replace a running app. " +
		"Then run this command in Terminal:\n\n" + Command
}

func availableSentence(current, latest string) string {
	return "Conn " + releaseTag(latest) + " is available (you have " + current + ")"
}

// BaseFrom is the releases address to ask, given CONN_UPDATE_BASE: ReleasesURL when blank.
func BaseFrom(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ReleasesURL
	}

	return trimmed
}

// ReleaseNotesURL is the page of the release tag on ReleasesURL.
func ReleaseNotesURL(tag string) string {
	return ReleasesURL + "/tag/" + releaseTag(tag)
}

// Tell is what the app says about event, given the version of this build.
func Tell(event Event, current string) Notice {
	switch event.Result.Kind {
	case Available:
		return tellAvailable(event, current)
	case Failed:
		return tellFailed(event)
	case UpToDate:
		return tellUpToDate(event, current)
	case Unchecked:
		return tellUnchecked(event, current)
	case Publishing:
		return tellPublishing(event)
	}

	panic("update.Tell: a Kind this switch does not know")
}

func tellAvailable(event Event, current string) Notice {
	latest := releaseTag(event.Result.Latest)
	notice := Notice{
		Dialog:  DialogNone,
		Title:   "",
		Message: "",
		Note:    availableSentence(current, latest),
		Label:   availableLabel(latest),
	}

	if event.Fresh {
		notice.Dialog = DialogOffer
		notice.Title = offerTitle(latest)
		notice.Message = offerMessage(current, latest)
	}

	return notice
}

func tellFailed(event Event) Notice {
	reason := failureReason(event.Result.Err)
	notice := Notice{
		Dialog: DialogNone, Title: "", Message: "", Label: "",
		Note: "could not check for updates: " + reason,
	}

	if event.Manual {
		notice.Dialog = DialogWarning
		notice.Title = "Could not check for updates"
		notice.Message = reason
	}

	return notice
}

func tellUpToDate(event Event, current string) Notice {
	if !event.Manual {
		return Notice{Dialog: DialogNone, Title: "", Message: "", Note: "", Label: ""}
	}

	return Notice{
		Dialog:  DialogInfo,
		Title:   "Conn is up to date (" + current + ")",
		Message: "The latest release is " + releaseTag(event.Result.Latest) + ".",
		Note:    "",
		Label:   "",
	}
}

func tellUnchecked(event Event, current string) Notice {
	if !event.Manual {
		return Notice{Dialog: DialogNone, Title: "", Message: "", Note: "", Label: ""}
	}

	return Notice{
		Dialog:  DialogInfo,
		Title:   "This is a development build, which does not check for updates",
		Message: "Its version is " + current + ", not a release such as v1.2.3.",
		Note:    "",
		Label:   "",
	}
}

func tellPublishing(event Event) Notice {
	latest := releaseTag(event.Result.Latest)
	notice := Notice{
		Dialog: DialogNone, Title: "", Message: "", Label: "",
		Note: "Conn " + latest + " is being published, without its app yet",
	}

	if event.Manual {
		notice.Dialog = DialogInfo
		notice.Title = "A new release is being published"
		notice.Message = "Try again in a few minutes."
	}

	return notice
}

// A bad tag is a bug in this package, not network input: Run reports only valid ones.
func releaseTag(tag string) string {
	if len(tag) > maxTagBytes {
		panic("update: a release tag longer than tagBytesMax reached the text")
	}

	if !versionPattern.MatchString(tag) {
		panic("update: a tag that is not a release version reached the text")
	}

	return tag
}
