package desk

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The limits on a notification the page asks for; testdata/notification-cases.json pins them.
const (
	MaxNotificationTitleRunes = 256
	MaxNotificationBodyRunes  = 1024
	MaxNotificationTagRunes   = 128
	MaxNotificationHrefRunes  = 512
)

// hrefPrefix starts every route of the page, so a notification can only open a page of Conn.
const hrefPrefix = "#/"

// ErrNotification is a notification the app will not show; the wrapping error says why.
var ErrNotification = errors.New("the notification cannot be shown")

// Notification is what the page asks the app to show.
type Notification struct {
	Title string
	Body  string
	Tag   string
	Href  string
}

// CheckNotification is nil when the app may show notification, else every problem with it.
func CheckNotification(notification Notification) error {
	return errors.Join(
		checkText("title", notification.Title, MaxNotificationTitleRunes, true),
		checkText("body", notification.Body, MaxNotificationBodyRunes, false),
		checkText("tag", notification.Tag, MaxNotificationTagRunes, true),
		checkText("href", notification.Href, MaxNotificationHrefRunes, true),
		checkHref(notification.Href),
	)
}

func checkText(field, text string, limit int, required bool) error {
	if required && text == "" {
		return fmt.Errorf("%w: the %s is empty", ErrNotification, field)
	}

	if !utf8.ValidString(text) {
		return fmt.Errorf("%w: the %s is not UTF-8", ErrNotification, field)
	}

	count := utf8.RuneCountInString(text)
	if count > limit {
		return fmt.Errorf("%w: the %s has %d characters, over the limit of %d",
			ErrNotification, field, count, limit)
	}

	if strings.ContainsFunc(text, unicode.IsControl) {
		return fmt.Errorf("%w: the %s has a control character", ErrNotification, field)
	}

	return nil
}

func checkHref(href string) error {
	if href == "" || strings.HasPrefix(href, hrefPrefix) {
		return nil
	}

	return fmt.Errorf("%w: the href is not a route of the page: it must start with %q",
		ErrNotification, hrefPrefix)
}
