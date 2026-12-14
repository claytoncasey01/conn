// Package codingtool names the AI coding tools besides Claude Code that Conn lists from terminals.
package codingtool

// tool is a coding tool by the app name it reports to its terminal (OSC 7501) and its own name.
type tool struct {
	app  string
	name string
}

func tools() []tool {
	return []tool{
		{app: "codex", name: "Codex"},
		{app: "antigravity", name: "Antigravity"},
		{app: "opencode", name: "OpenCode"},
	}
}

// Listed is every tool Conn lists, by the app name it reports.
func Listed() []string {
	apps := make([]string, 0, len(tools()))
	for _, listed := range tools() {
		apps = append(apps, listed.app)
	}

	return apps
}

// IsListed says whether app is a tool Conn lists.
func IsListed(app string) bool {
	_, found := find(app)

	return found
}

// NameOf is the tool's own name for app, or app itself for a tool Conn does not list.
func NameOf(app string) string {
	listed, found := find(app)
	if !found {
		return app
	}

	return listed.name
}

func find(app string) (tool, bool) {
	for _, listed := range tools() {
		if listed.app == app {
			return listed, true
		}
	}

	return tool{app: "", name: ""}, false
}
