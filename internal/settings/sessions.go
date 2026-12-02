package settings

import (
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/termapp"
)

// Where a session Conn starts opens (Sessions.Where).
const (
	// WhereInside runs the session on a terminal Conn hosts, shown on its pages.
	WhereInside = "inside"
	// WhereTerminal asks the terminal app (Sessions.TerminalApp) to run it in a new window.
	WhereTerminal = "terminal"
	// WhereCommand starts nothing and shows the command for the person to paste.
	WhereCommand = "command"
)

// The terminal apps a session can open in (Sessions.TerminalApp), as termapp names them.
const (
	// AppCmux opens a session in a new cmux workspace.
	AppCmux = string(termapp.Cmux)
	// AppRex opens a session in a new Rex window.
	AppRex = string(termapp.Rex)
)

// Where a session opens in Rex (Sessions.RexPlacement).
const (
	// PlaceConn opens it in the Rex session Conn made and labelled conn.
	PlaceConn = "conn"
	// PlaceSession opens it in the Rex session the person picked (Sessions.RexSession).
	PlaceSession = "session"
)

const (
	// SectionSessions is where sessions open.
	SectionSessions = "sessions"

	// keyAdvisor is the section's key for the advisor of the sessions Conn starts.
	keyAdvisor = "advisor"

	// keyTerminalApp, keyRexPlacement and keyRexSession are the section's keys for the terminal
	// app and for where a session opens in Rex.
	keyTerminalApp  = "terminalApp"
	keyRexPlacement = "rexPlacement"
	keyRexSession   = "rexSession"

	// rexSessionEmpty is what is wrong with a placement in a Rex session when none is picked.
	rexSessionEmpty = "sessions.rexSession is empty"

	// rexSessionRefusal is that problem as a PUT is refused for it.
	rexSessionRefusal = rexSessionEmpty +
		": pick a Rex session, or set rexPlacement to " + PlaceConn

	// retiredTerminalCommand is a key an earlier build read: a program of the person's own to
	// open sessions with. No setting may name a program, so it is never read, and a file that
	// holds it says so.
	retiredTerminalCommand = "terminalCommand"
)

// Sessions is where the sessions Conn starts open, whether the sessions open at a quit are
// resumed at the next launch, and the advisor the sessions Conn starts run unless a start picks
// another (one of advisor.Choices). TerminalApp is the app a session set to open in a terminal
// opens in (AppCmux or AppRex). RexPlacement is where a session opens in Rex: PlaceConn, or
// PlaceSession for the Rex session RexSession (a Rex session id, empty only when none is picked,
// and then the placement is PlaceConn). No field names a program: a terminal app is cmux
// (CONN_CMUX) or Rex (CONN_REX).
type Sessions struct {
	Where          string `json:"where"`
	ResumeOnLaunch bool   `json:"resumeOnLaunch"`
	Advisor        string `json:"advisor"`
	TerminalApp    string `json:"terminalApp"`
	RexPlacement   string `json:"rexPlacement"`
	RexSession     string `json:"rexSession"`
}

// sessionsDefaults are a fresh install's: inside Conn, resume on launch, Claude Code's own
// advisor, and cmux (or the conn session, in Rex).
func sessionsDefaults() Sessions {
	return Sessions{
		Where: WhereInside, ResumeOnLaunch: true, Advisor: advisor.Default,
		TerminalApp: AppCmux, RexPlacement: PlaceConn, RexSession: "",
	}
}

// wheres are the choices of Sessions.Where.
func wheres() []string { return []string{WhereInside, WhereTerminal, WhereCommand} }

// apps are the choices of Sessions.TerminalApp.
func apps() []string { return []string{AppCmux, AppRex} }

// placements are the choices of Sessions.RexPlacement.
func placements() []string { return []string{PlaceConn, PlaceSession} }

// readSessions reads the section leniently: each field that cannot be read is its default, with
// a note in found. A terminal command an earlier build kept is left unread, with a note.
func readSessions(raw any, present bool, found *problems) Sessions {
	object := section(raw, present, SectionSessions, found)
	value := sessionsDefaults()

	value.Where = sessionChoice(object, "where", wheres(), WhereInside, found,
		"using "+WhereInside)

	_, retired := object.Get(retiredTerminalCommand)
	if retired {
		found.addf("sessions.terminalCommand is no longer read: a session set to open in a " +
			"terminal opens in the terminal app chosen in Settings, and saving this section " +
			"drops it")
	}

	value.ResumeOnLaunch = boolField(object, "resumeOnLaunch", true, SectionSessions, found)

	chosen, choicePresent := object.Get(keyAdvisor)
	if choicePresent {
		choice, isChoice := advisorOf(chosen)
		if !isChoice {
			found.addf("sessions.advisor %s is not a choice: using %s", show(chosen),
				advisor.Default)
		}

		value.Advisor = choice
	}

	value.TerminalApp = sessionChoice(object, keyTerminalApp, apps(), AppCmux, found,
		"using "+AppCmux)
	value.RexPlacement = sessionChoice(object, keyRexPlacement, placements(), PlaceConn, found,
		"using "+PlaceConn)
	value.RexSession = sessionRexSession(object, found, "using none")

	if rexSessionUnpicked(value) {
		found.addf("%s: using %s", rexSessionEmpty, PlaceConn)

		value.RexPlacement = PlaceConn
	}

	return value
}

// sessionChoice is the choice key holds in object, or fallback when it is left out or is not one
// of options (the latter with the problem, and then fix, in found). fix is what a lenient read
// uses instead ("using …"), or what a PUT should set ("set it to …").
func sessionChoice(
	object *js.Object, key string, options []string, fallback string, found *problems, fix string,
) string {
	raw, present := object.Get(key)
	if !present {
		return fallback
	}

	chosen, isChoice := choiceOf(raw, options, fallback)
	if !isChoice {
		found.addf("sessions.%s %s is not a choice: %s", key, show(raw), fix)
	}

	return chosen
}

// sessionRexSession is the Rex session id the section holds, none when it is left out, or none
// with the problem, and then fix, in found when it is neither empty nor an id.
func sessionRexSession(object *js.Object, found *problems, fix string) string {
	raw, present := object.Get(keyRexSession)
	if !present {
		return ""
	}

	identifier, isID := rexSessionOf(raw)
	if !isID {
		found.addf("sessions.%s %s is not a Rex session id: %s", keyRexSession, show(raw), fix)
	}

	return identifier
}

// validateSessions reads the section as a PUT sends it, noting every problem in found. A field
// left out is its default here; the store keeps the saved one in its place. A key that is no
// setting, the retired terminal command among them, is not read, so it is never saved.
func validateSessions(object *js.Object, found *problems) Sessions {
	value := sessionsDefaults()

	value.Where = sessionChoice(object, "where", wheres(), WhereInside, found,
		"set it to "+orList(wheres()))

	resume, resumePresent := object.Get("resumeOnLaunch")
	if resumePresent {
		typed, isBool := resume.(bool)
		if !isBool {
			found.addf("sessions.resumeOnLaunch %s is not true or false: set it to true or false",
				show(resume))
		}

		value.ResumeOnLaunch = typed
	}

	chosen, choicePresent := object.Get(keyAdvisor)
	if choicePresent {
		choice, isChoice := advisorOf(chosen)
		if !isChoice {
			found.addf("sessions.advisor %s is not a choice: set it to %s", show(chosen),
				advisor.List())
		}

		value.Advisor = choice
	}

	value.TerminalApp = sessionChoice(object, keyTerminalApp, apps(), AppCmux, found,
		"set it to "+orList(apps()))
	value.RexPlacement = sessionChoice(object, keyRexPlacement, placements(), PlaceConn, found,
		"set it to "+orList(placements()))
	value.RexSession = sessionRexSession(object, found, "pick a session in Settings")

	// A key left out takes the saved value, so the pair is checked here only when both are sent;
	// the store checks it again once the saved ones are in. A session that is no id is already
	// said, so only one sent empty is said here.
	_, placementPresent := object.Get(keyRexPlacement)
	sent, sessionPresent := object.Get(keyRexSession)

	if placementPresent && sessionPresent && sent == "" && rexSessionUnpicked(value) {
		found.addf("%s", rexSessionRefusal)
	}

	return value
}

// rexSessionUnpicked is whether value places sessions in a Rex session and picks none.
func rexSessionUnpicked(value Sessions) bool {
	return value.RexPlacement == PlaceSession && value.RexSession == ""
}

// choiceOf is raw when it is one of options, else fallback and false.
func choiceOf(raw any, options []string, fallback string) (string, bool) {
	text, isText := raw.(string)
	if !isText {
		return fallback, false
	}

	if !slices.Contains(options, text) {
		return fallback, false
	}

	return text, true
}

// rexSessionOf is raw when it is empty or a Rex session id, else none and false.
func rexSessionOf(raw any) (string, bool) {
	text, isText := raw.(string)
	if !isText {
		return "", false
	}

	if text != "" && !termapp.IsRexID(text, termapp.RexSessionPrefix) {
		return "", false
	}

	return text, true
}

// orList is options as a person reads them: "a", "a or b", "a, b or c".
func orList(options []string) string {
	last := len(options) - 1
	if last <= 0 {
		return strings.Join(options, "")
	}

	return strings.Join(options[:last], ", ") + " or " + options[last]
}

// advisorOf is raw when it is one of advisor.Choices, else advisor.Default and false.
func advisorOf(raw any) (string, bool) {
	choice, isChoice := advisor.Of(raw)
	if !isChoice {
		return advisor.Default, false
	}

	return choice, true
}
