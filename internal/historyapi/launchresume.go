package historyapi

import (
	"context"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/sessionarg"
)

// ResumeAtLaunch is the session that resumes sessionID in folder at launch, or false.
func (a *API) ResumeAtLaunch(ctx context.Context, sessionID, folder string) (pty.Spec, bool) {
	if a.deps.Dry() {
		return pty.Spec{}, false
	}

	if !sessionarg.IsSessionID(sessionID) {
		return pty.Spec{}, false
	}

	info, found, err := a.deps.DB.ResumeInfo(ctx, sessionID)
	if err != nil {
		return pty.Spec{}, false
	}

	if a.resumable(ctx, sessionID, info, found) != nil {
		return pty.Spec{}, false
	}

	if info.Cwd != folder {
		return pty.Spec{}, false
	}

	if !a.allowedFolder(info.Cwd) {
		return pty.Spec{}, false
	}

	var name *string
	if info.Named {
		name = &info.Name
	}

	args, err := a.resumeArgs(sessionID, name, info.Cwd)
	if err != nil {
		return pty.Spec{}, false
	}

	a.mutex.Lock()
	a.openedAt[sessionID] = a.deps.Now()
	a.mutex.Unlock()

	return ResumeSpec(a.deps.Claude, args, info.Cwd, sessionarg.SafeName(info.Name, sessionID)),
		true
}

func (a *API) allowedFolder(folder string) bool {
	if a.deps.RepoOf == nil {
		return false
	}

	if a.deps.Allow == nil {
		return false
	}

	return repos.Allowed(a.deps.RepoOf(folder), a.deps.Allow())
}
