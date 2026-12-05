package newsession

import (
	"fmt"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/sessionarg"
)

const (
	keyRepo       = "repo"
	keyName       = "name"
	keyAdvisor    = "advisor"
	maxNameBytes  = 256
	flagSessionID = "--session-id"
	flagName      = "--name"
)

type startRequest struct {
	Repo    string
	Name    string
	Advisor string
}

// The body is data only: repo keys the allowlist, name is made safe, advisor picks a row.
func parseRequest(body *js.Object) (startRequest, []string) {
	problems := []string{}

	fields := requestFields()

	for _, key := range body.Keys() {
		if slices.Contains(fields, key) {
			continue
		}

		problems = append(problems, fmt.Sprintf("%q is not a field of a new session: send only "+
			"%s and %s.", js.Cut(key, maxNameBytes), strings.Join(fields[:len(fields)-1], ", "),
			fields[len(fields)-1]))
	}

	repo, repoProblems := repoOf(body)
	problems = append(problems, repoProblems...)

	name, nameProblems := nameOf(body)
	problems = append(problems, nameProblems...)

	raw, _ := body.Get(keyAdvisor)

	chosen, isChoice := advisor.Requested(raw)
	if !isChoice {
		problems = append(problems, "The "+advisor.MustBe()+".")
	}

	return startRequest{Repo: repo, Name: name, Advisor: chosen}, problems
}

func requestFields() []string { return []string{keyRepo, keyName, keyAdvisor} }

func repoOf(body *js.Object) (string, []string) {
	raw, present := body.Get(keyRepo)
	if !present {
		return "", []string{"Choose a repository."}
	}

	repo, isText := raw.(string)
	if !isText {
		return "", []string{"The repository must be a name such as owner/name."}
	}

	if !repos.IsName(repo) {
		return "", []string{"The repository must be a name such as owner/name."}
	}

	return repo, nil
}

func nameOf(body *js.Object) (string, []string) {
	raw, present := body.Get(keyName)
	if !present {
		return "", nil
	}

	if raw == nil {
		return "", nil
	}

	name, isText := raw.(string)
	if !isText {
		return "", []string{"The name must be text."}
	}

	if name == "" {
		return "", nil
	}

	safe, err := safeName(name)
	if err != nil {
		return "", []string{err.Error()}
	}

	return safe, nil
}

// A name with nothing left once reduced is refused, not replaced.
func safeName(name string) (string, error) {
	if len(name) > maxNameBytes {
		return "", fmt.Errorf("%w: the name is %d bytes, more than %d", launch.ErrInvalidSession,
			len(name), maxNameBytes)
	}

	err := launch.CheckName(name)
	if err != nil {
		return "", fmt.Errorf("checking the name: %w", err)
	}

	safe := sessionarg.SafeName(name, "")
	if safe == "" {
		return "", fmt.Errorf("%w: the name must hold a letter or a digit (A-Z, a-z, 0-9)",
			launch.ErrInvalidSession)
	}

	return safe, nil
}

func specOf(claude, sessionID, folder string, request startRequest) pty.Spec {
	if !sessionarg.IsSessionID(sessionID) {
		panic(fmt.Sprintf("newsession: the conversation id %q is not a UUID", sessionID))
	}

	argv := []string{claude, flagSessionID, sessionID}
	name := request.Name

	if name != "" {
		argv = append(argv, flagName, name)
	}

	argv = append(argv, advisor.Args(request.Advisor)...)

	if name == "" {
		_, repoName, _ := strings.Cut(request.Repo, "/")
		name = sessionarg.SafeName(repoName, sessionID)
	}

	return pty.Spec{Argv: argv, Dir: folder, Env: nil, Name: name}
}
