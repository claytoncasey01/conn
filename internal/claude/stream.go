package claude

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
)

// Ways a run fails, for errors.Is.
var (
	ErrNoResult     = errors.New("without a result")
	ErrReported     = errors.New("claude reported an error")
	ErrDenied       = errors.New("tools were denied")
	ErrNoStructured = errors.New("no structured answer came back")
	ErrTimedOut     = errors.New("timed out")
	ErrCancelled    = errors.New("cancelled")
)

const (
	maxStderrShown   = 300
	maxReportedShown = 400

	claudeAIPrefix     = "claude.ai "
	claudeAIToolPrefix = mcpToolPrefix + "claude_ai_"
)

// Answer is what a run answered: Structured when Opts.Schema was set, else Text.
type Answer struct {
	Text       string
	Structured any
}

type reportedError struct{ text string }

func (e reportedError) Error() string { return e.text }

func (e reportedError) Unwrap() error { return ErrReported }

type stream struct {
	opts  Opts
	final *js.Object
}

func (s *stream) read(line []byte) {
	parsed, err := js.Parse(line)
	if err != nil {
		return
	}

	event, isObject := parsed.(*js.Object)
	if !isObject {
		return
	}

	switch text(event, "type") {
	case "system":
		if text(event, "subtype") == "init" {
			s.started(event)
		}
	case "assistant":
		s.stepped(event)
	case "result":
		s.final = event
	}
}

func (s *stream) started(event *js.Object) {
	needing := []string{}

	for _, item := range list(event, "mcp_servers") {
		server, isObject := item.(*js.Object)
		if !isObject {
			continue
		}

		name, watched := watchedConnector(server)
		if !watched {
			continue
		}

		if slices.Contains(needing, name) {
			continue
		}

		needing = append(needing, name)
	}

	needing = append(needing, missingConnectors(event, s.opts.AllowedTools)...)

	if len(needing) == 0 {
		return
	}

	if s.opts.OnAuth != nil {
		s.opts.OnAuth(needing)
	}
}

func watchedConnectors() []string { return []string{"Atlassian", "Slack"} }

// missingConnectors are the connectors a run is allowed to use that the account does not have.
func missingConnectors(event *js.Object, allowed []string) []string {
	servers, isListed := value(event, "mcp_servers").([]any)
	if !isListed {
		return nil
	}

	missing := []string{}

	for _, watched := range watchedConnectors() {
		if !allowsPrefix(allowed, claudeAIToolPrefix+watched) {
			continue
		}

		if !hasConnector(servers, watched) {
			missing = append(missing, watched)
		}
	}

	return missing
}

func hasConnector(servers []any, connector string) bool {
	return slices.ContainsFunc(servers, func(item any) bool {
		server, isObject := item.(*js.Object)

		return isObject && strings.HasPrefix(text(server, "name"), claudeAIPrefix+connector)
	})
}

func watchedConnector(server *js.Object) (string, bool) {
	if text(server, "status") != "needs-auth" {
		return "", false
	}

	name := text(server, "name")
	for _, watched := range watchedConnectors() {
		if strings.HasPrefix(name, claudeAIPrefix+watched) {
			return strings.TrimSuffix(strings.TrimPrefix(name, claudeAIPrefix), " MCP"), true
		}
	}

	return "", false
}

func (s *stream) stepped(event *js.Object) {
	if s.opts.OnProgress == nil {
		return
	}

	message, isObject := value(event, "message").(*js.Object)
	if !isObject {
		return
	}

	for _, item := range list(message, "content") {
		block, isBlock := item.(*js.Object)
		if !isBlock {
			continue
		}

		if text(block, "type") != "tool_use" {
			continue
		}

		name := text(block, "name")
		if name == "" {
			continue
		}

		if name == toolSearch {
			continue
		}

		s.opts.OnProgress(StepLabel(name, value(block, "input")))
	}
}

func outcome(final *js.Object, opts Opts, exit, stderr string) (Answer, error) {
	if final == nil {
		detail := ""
		if stderr != "" {
			detail = ": " + js.Slice(js.Trim(stderr), maxStderrShown)
		}

		return Answer{}, fmt.Errorf("claude exited %s %w%s", exit, ErrNoResult, detail)
	}

	if js.Truthy(value(final, "is_error")) {
		return Answer{}, reportedError{text: js.Slice(reported(final), maxReportedShown)}
	}

	err := denials(final, opts)
	if err != nil {
		return Answer{}, err
	}

	return answered(final, opts)
}

func reported(final *js.Object) string {
	if result := value(final, "result"); result != nil {
		return js.String(result)
	}

	messages := []string{}

	for _, item := range list(final, "errors") {
		message, isText := item.(string)
		if isText && message != "" {
			messages = append(messages, message)
		}
	}

	if len(messages) == 0 {
		return ErrReported.Error()
	}

	return strings.Join(messages, "; ")
}

func denials(final *js.Object, opts Opts) error {
	denied := deniedTools(final)
	if len(denied) == 0 {
		return nil
	}

	if !opts.Lenient {
		return fmt.Errorf("%w: %s", ErrDenied, strings.Join(denied, ", "))
	}

	if opts.OnDenied != nil {
		opts.OnDenied(denied)
	}

	return nil
}

func answered(final *js.Object, opts Opts) (Answer, error) {
	if opts.Schema != "" {
		structured := value(final, "structured_output")
		if structured == nil {
			return Answer{}, ErrNoStructured
		}

		return Answer{Text: "", Structured: structured}, nil
	}

	answer := ""
	if result := value(final, "result"); result != nil {
		answer = js.String(result)
	}

	return Answer{Text: answer, Structured: nil}, nil
}

func deniedTools(final *js.Object) []string {
	denied := []string{}

	for _, item := range list(final, "permission_denials") {
		name := ""
		if denial, isObject := item.(*js.Object); isObject {
			name = joinedText(value(denial, "tool_name"))
		}

		if slices.Contains(denied, name) {
			continue
		}

		denied = append(denied, name)
	}

	return denied
}

func joinedText(item any) string {
	if item == nil {
		return ""
	}

	return js.String(item)
}

func value(object *js.Object, key string) any {
	found, _ := object.Get(key)

	return found
}

func text(object *js.Object, key string) string {
	found, _ := value(object, key).(string)

	return found
}

func list(object *js.Object, key string) []any {
	found, _ := value(object, key).([]any)

	return found
}
