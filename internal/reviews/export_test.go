package reviews

import "math"

func (r *Reviews) Settle() { r.work.Wait() }

func (r *Reviews) NoDiscovery() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.nextDiscovery = math.Inf(1)
}

func (r *Reviews) WithFile(change func(file *File)) {
	r.mu.Lock()
	defer r.mu.Unlock()

	change(r.file)
}

func (r *Reviews) IdleSince(sessionID string) (float64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	at, found := r.idleSince[sessionID]

	return at, found
}

func (r *Reviews) NextLook(sessionID string) float64 {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.nextLook[sessionID]
}

func (r *Reviews) SetIdleSince(sessionID string, at float64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.idleSince[sessionID] = at
}

func (r *Reviews) ScanSince(now float64, channel string) *string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.scanSince(&scanPlan{now: now, unmatched: nil, threads: nil}, channel)
}

func (r *Reviews) SetPausedUntil(until float64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.pausedUntil = &until
}

func (r *Reviews) SetDeps(change func(deps *Deps)) {
	r.mu.Lock()
	defer r.mu.Unlock()

	change(&r.deps)
}

const MaxReviewBodyUnits = maxReviewBodyUnits

const (
	MaxDiffTries = maxDiffTries
	DiffRetryMs  = diffRetryMs
)

var (
	ErrDiffUnsafe   = errDiffUnsafe
	ErrDiffTooLarge = errDiffTooLarge
)

var (
	ErrBadVerdict      = errBadVerdict
	ErrBadFindings     = errBadFindings
	ErrBlockerApproved = errBlockerApproved
	ErrReviewTooLong   = errReviewTooLong
	ErrPostUnsafe      = errPostUnsafe
	ErrPostRefused     = errPostRefused
)

const (
	TextPostNoPR       = textPostNoPR
	TextPostNoDraft    = textPostNoDraft
	TextPostRewritten  = textPostRewritten
	TextPostInFlight   = textPostInFlight
	TextPostReading    = textPostReading
	TextPostChecking   = textPostChecking
	TextPostUnread     = textPostUnread
	TextPostPosted     = textPostPosted
	TextPostSetAside   = textPostSetAside
	TextPostEnded      = textPostEnded
	TextPostNotAllowed = textPostNotAllowed
	TextPostGitHubOff  = textPostGitHubOff
)

func RefusedPost(message string) error {
	return &postError{message: message, err: errPostRefused}
}

var ErrLookupUnsafe = errLookupUnsafe
