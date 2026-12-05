package update

import (
	"net/url"
	"time"
)

const CheckTimeout time.Duration = checkTimeout

const MaxTagBytes = maxTagBytes

const ResponseHeaderTimeout time.Duration = responseHeaderTimeout

const StartDelay time.Duration = startDelay

const CheckEvery time.Duration = checkEvery

var (
	ErrBadBase     = errBadBase
	ErrNoRedirect  = errNoRedirect
	ErrStatus      = errStatus
	ErrRequest     = errRequest
	ErrBadLocation = errBadLocation
	ErrAppStatus   = errAppStatus
)

func TagFrom(location string, request *url.URL, basePath string) (string, error) {
	return tagFrom(location, request, basePath)
}

func OffValues() []string { return offValues() }

func Newer(current, latest string) bool { return newer(current, latest) }

func Evaluate(current, latest string, fetchErr error) Result {
	return evaluate(current, latest, fetchErr)
}

func FailureReason(err error) string { return failureReason(err) }

func AvailableLabel(latest string) string { return availableLabel(latest) }

func OfferTitle(latest string) string { return offerTitle(latest) }

func OfferMessage(current, latest string) string { return offerMessage(current, latest) }

func WithApp(available Result, attached bool, appErr error) Result {
	return withApp(available, attached, appErr)
}
