package pty

import (
	"slices"
	"strings"
)

func replacedVariables() []string {
	return []string{"TERM=xterm-256color", "COLORTERM=truecolor"}
}

func deniedNames() []string {
	return slices.Concat(terminalNames(), multiplexerNames(), parentSessionNames(),
		parentPolicyNames(), parentTokenNames())
}

// terminalNames would make a program use the parent terminal's features, such as kitty keys.
func terminalNames() []string {
	return []string{
		"TERM_PROGRAM", "TERM_PROGRAM_VERSION", "TERM_SESSION_ID", "TERM_FEATURES", "TERMINFO",
		"TERMCAP", "COLORFGBG", "COLUMNS", "LINES", "LC_TERMINAL", "LC_TERMINAL_VERSION",
		"VTE_VERSION", "WINDOWID", "TERMINAL_EMULATOR", "TILIX_ID", "TERMINATOR_UUID",
		"WT_SESSION", "WT_PROFILE_ID", "SSH_TTY", "__CFBUNDLEIDENTIFIER",
	}
}

// multiplexerNames name a parent multiplexer's or editor's control sockets.
func multiplexerNames() []string {
	return []string{
		"TMUX", "STY", "WINDOW", "ZELLIJ", "NVIM", "NVIM_LISTEN_ADDRESS", "VIM_TERMINAL",
		"INSIDE_EMACS",
	}
}

// parentSessionNames would make a hosted claude act as a parent Claude Code session's child.
func parentSessionNames() []string {
	return []string{
		"CLAUDECODE", "CLAUDE_PID", "CLAUDE_EFFORT", "CLAUDE_CODE_ENTRYPOINT",
		"CLAUDE_CODE_EXECPATH", "CLAUDE_CODE_CHILD_SESSION", "CLAUDE_CODE_MESSAGING_SOCKET",
		"CLAUDE_CODE_SSE_PORT", "CLAUDE_CODE_TOOL_USE_ID", "CLAUDE_CODE_REMOTE",
		"CLAUDE_CODE_REMOTE_SESSION_ID", "CLAUDE_CODE_REMOTE_SESSION_UUID",
		"CLAUDE_CODE_REMOTE_SESSION_ORIGIN", "CLAUDE_CODE_CLOUD_SESSION_ID",
		"CLAUDE_CODE_PROJECTS_SESSION", "CLAUDE_CODE_RESUME_FROM_SESSION",
		"CLAUDE_CODE_TMUX_SESSION", "CLAUDE_CODE_CONTAINER_ID", "CLAUDE_CODE_CCR_WORKER_SOCKET",
		"CLAUDE_CODE_TEAMMATE_COMMAND", "CLAUDE_CODE_AGENT", "CLAUDE_CODE_SPAWNED_BY_SERVER",
		"CLAUDE_CODE_INVOKED_SKILLS", "CLAUDE_CODE_TASK_LIST_ID",
		"CLAUDE_CODE_MCP_SERVE_WORKSPACE_ROOT", "CLAUDE_CODE_AGENT_VIEW_RELAUNCH",
		"CLAUDE_AGENTS_AUTO_RELAUNCHED_AT", "CLAUDE_RELAUNCH_SESSION_ADD_DIRS",
		"CLAUDE_PTY_HOST_EXEC", "CLAUDE_PTY_HOST_NO_STABLE_PATH", "CLAUDE_PLUGIN_ROOT",
		"CLAUDE_PLUGIN_DATA", "CLAUDE_SCRIPT_HOOK_ACK", "CLAUDE_SESSION_ID",
		"CLAUDE_SESSION_SURFACE", "CLAUDE_SSH_DAEMON_CHILD", "CLAUDE_INTERNAL_SESSION_TASK_LIST_ID",
		"CLAUDE_INTERNAL_ASSISTANT_TEAM_NAME", "CLAUDE_AGENT_SDK_VERSION",
		"CLAUDE_AGENT_SDK_CLIENT_APP", "AI_AGENT",
	}
}

// parentPolicyNames hand a parent's trust and permission decisions down; a session asks anew.
func parentPolicyNames() []string {
	return []string{
		"CLAUDE_CODE_IGNORE_PERSISTED_TRUST", "CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS",
		"CLAUDE_CODE_DISABLE_INLINE_SHELL_RM_PROMPT", "CLAUDE_CODE_DISABLE_MOUNTED_DRIVE_RM_PROMPT",
		"CLAUDE_CODE_DISABLE_SUBSTITUTION_RM_PROMPT", "CLAUDE_CODE_DISABLE_DANGEROUS_RM_TIMEOUT",
		"CLAUDE_CODE_DISABLE_ULTRAREVIEW_TRUST_CHECK", "CLAUDE_CODE_MANAGED_SETTINGS_PATH",
		"CLAUDE_CODE_DISABLE_ADMIN_ENV_UNION", "CLAUDE_CODE_DISABLE_POLICY_SKILLS",
		"CLAUDE_CODE_SANDBOXED", "CLAUDE_CODE_REMOTE_TOOLS_HOST_ALLOWS_UNATTENDED",
		"CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST", "CLAUDE_CODE_AUTO_MODE_EXTERNAL_PERMISSIONS",
		"CLAUDE_CHROME_PERMISSION_MODE",
	}
}

// parentTokenNames carry a parent's tokens, or descriptors only the parent holds.
func parentTokenNames() []string {
	return []string{
		"CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_CODE_MCP_SERVE_AUTH_TOKEN",
		"CLAUDE_CODE_SESSIONS_OAUTH_TOKEN", "CLAUDE_SESSION_INGRESS_TOKEN_FILE",
		"CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR", "CLAUDE_CODE_GATEWAY_TOKEN_FILE_DESCRIPTOR",
		"CLAUDE_CODE_WEBSOCKET_AUTH_FILE_DESCRIPTOR",
	}
}

// deniedPrefixes drop every variable whose name starts with one, unless keptNames has it.
func deniedPrefixes() []string {
	return []string{
		"CONN_", "CMUX_", "REX_",
		"GHOSTTY_", "KITTY_", "ITERM_", "WEZTERM_", "ALACRITTY_", "KONSOLE_", "XTERM_", "WARP_",
		"VSCODE_",
		"TMUX_", "ZELLIJ_",
		"CLAUDE_CODE_SESSION_", "CLAUDE_CODE_BRIDGE_", "CLAUDE_BRIDGE_", "CLAUDE_BG_",
		"CLAUDE_CODE_HOST_", "CLAUDE_CODE_RELAUNCH_", "CLAUDE_RUNNER_", "CLAUDE_CODE_WORKER_",
		"CLAUDE_CODE_EVAL_", "CLAUDE_CODE_TEST_", "CLAUDE_TEST_",
	}
}

// keptNames are the person's own settings that a denied prefix would otherwise drop.
func keptNames() []string {
	return []string{"CLAUDE_CODE_SESSION_START_ANNOUNCEMENTS_BEFORE_PROMPT"}
}

type environmentRules struct {
	denied   map[string]bool
	kept     map[string]bool
	prefixes []string
}

func newEnvironmentRules() environmentRules {
	rules := environmentRules{
		denied: make(map[string]bool), kept: make(map[string]bool), prefixes: deniedPrefixes(),
	}

	for _, name := range deniedNames() {
		rules.denied[name] = true
	}

	for _, entry := range replacedVariables() {
		name, _, _ := strings.Cut(entry, "=")
		rules.denied[name] = true
	}

	for _, name := range keptNames() {
		rules.kept[name] = true
	}

	return rules
}

// ChildEnv is parent less what the tables deny; never nil, which os/exec reads as inherit.
func ChildEnv(parent []string) []string {
	rules := newEnvironmentRules()
	replaced := replacedVariables()
	child := make([]string, 0, len(parent)+len(replaced))

	for _, entry := range parent {
		if rules.keep(entry) {
			child = append(child, entry)
		}
	}

	return append(child, replaced...)
}

func (rules environmentRules) keep(entry string) bool {
	name, _, found := strings.Cut(entry, "=")
	if !found {
		return false
	}

	if name == "" {
		return false
	}

	upper := strings.ToUpper(name)

	if rules.denied[upper] {
		return false
	}

	if rules.kept[upper] {
		return true
	}

	for _, prefix := range rules.prefixes {
		if strings.HasPrefix(upper, prefix) {
			return false
		}
	}

	return true
}
