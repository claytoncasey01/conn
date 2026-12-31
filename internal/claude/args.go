// Package claude runs headless Claude Code (`claude -p`) for Conn's helpers.
package claude

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
)

// HelperPrefix starts the name of every helper run, so the session list can hide them.
const HelperPrefix = "conn:"

const (
	budgetUSDDefault = 1.0

	defaultTimeout = 10 * time.Minute

	maxStepArgument = 70

	mcpToolPrefix      = "mcp__"
	claudeAIToolPrefix = mcpToolPrefix + "claude_ai_"

	toolSearch = "ToolSearch"
)

var connectorTool = regexp.MustCompile(`^` + claudeAIToolPrefix + `(.+?)__(.+)$`)

// Opts describe one run.
type Opts struct {
	Prompt       string
	Model        string
	Name         string
	AllowedTools []string
	// DisallowedTools never run, whatever a permission rule allows: deny beats allow.
	DisallowedTools []string
	Dir             string
	AddDirs         []string
	Schema          string
	BudgetUSD       float64
	Timeout         time.Duration
	Lenient         bool
	NoMCP           bool
	OnDenied        func(tools []string)
	OnProgress      func(line string)
	OnAuth          func(needing []string)
}

func (o Opts) budgetUSD() float64 {
	if o.BudgetUSD == 0 {
		return budgetUSDDefault
	}

	return o.BudgetUSD
}

func (o Opts) timeout() time.Duration {
	if o.Timeout == 0 {
		return defaultTimeout
	}

	return o.Timeout
}

// Args is the command line for a run, after the program name.
func Args(opts Opts) []string {
	args := []string{
		"-p",
		"--model", opts.Model,
		"--name", HelperPrefix + opts.Name,
		"--output-format", "stream-json",
		"--verbose",
		"--permission-mode", "dontAsk",
		"--no-session-persistence",
		"--disable-slash-commands",
		"--max-budget-usd", js.Number(opts.budgetUSD()),
	}

	if opts.NoMCP {
		args = append(args, "--strict-mcp-config")
	}

	// --add-dir takes every folder up to the next flag, so --tools must follow it.
	if len(opts.AddDirs) > 0 {
		args = append(args, "--add-dir")
		args = append(args, opts.AddDirs...)
	}

	// --allowedTools alone is not enough: dontAsk still honours the user's permissions.allow rules.
	args = append(args, "--tools", strings.Join(offeredTools(opts), ","))

	if len(opts.DisallowedTools) > 0 {
		args = append(args, "--disallowedTools")
		args = append(args, opts.DisallowedTools...)
	}

	if opts.Schema != "" {
		args = append(args, "--json-schema", opts.Schema)
	}

	if len(opts.AllowedTools) > 0 {
		args = append(args, "--allowedTools")
		args = append(args, opts.AllowedTools...)
	}

	return args
}

// Without ToolSearch, Claude Code loads every tool of every connector into the first request.
func offeredTools(opts Opts) []string {
	tools := BuiltinTools(opts.AllowedTools)
	if opts.NoMCP {
		return tools
	}

	if !allowsPrefix(opts.AllowedTools, mcpToolPrefix) {
		return tools
	}

	return append(tools, toolSearch)
}

func allowsPrefix(allowed []string, prefix string) bool {
	return slices.ContainsFunc(allowed, func(tool string) bool {
		return strings.HasPrefix(tool, prefix)
	})
}

// BuiltinTools are the built-in tool names an allow list asks for: "Bash(git log:*)" is Bash.
func BuiltinTools(allowed []string) []string {
	names := []string{}

	for _, tool := range allowed {
		if strings.HasPrefix(tool, mcpToolPrefix) {
			continue
		}

		name, _, _ := strings.Cut(tool, "(")

		name = js.Trim(name)
		if name == "" {
			continue
		}

		if slices.Contains(names, name) {
			continue
		}

		names = append(names, name)
	}

	return names
}

// StepLabel is the progress line for one tool call.
func StepLabel(tool string, input any) string {
	match := connectorTool.FindStringSubmatch(tool)
	if match != nil {
		return strings.TrimSuffix(match[1], "_MCP") + ": " + match[2]
	}

	argument := js.Slice(js.CollapseSpace(stepArgument(input)), maxStepArgument)
	if argument == "" {
		return tool
	}

	return tool + " " + argument
}

func stepArgument(input any) string {
	object, isObject := input.(*js.Object)
	if !isObject {
		return ""
	}

	for _, key := range []string{"file_path", "pattern", "path", "command"} {
		value, found := object.Get(key)
		if !found {
			continue
		}

		if value == nil {
			continue
		}

		return js.String(value)
	}

	return ""
}
