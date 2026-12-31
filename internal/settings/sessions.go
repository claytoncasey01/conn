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
	WhereInside   = "inside"
	WhereTerminal = "terminal"
	WhereCommand  = "command"
)

// The terminal apps a session can open in (Sessions.TerminalApp).
const (
	AppCmux = string(termapp.Cmux)
	AppRex  = string(termapp.Rex)
)

// Where a session opens in Rex (Sessions.RexPlacement).
const (
	PlaceConn    = "conn"
	PlaceSession = "session"
)

const (
	// SectionSessions is where sessions open.
	SectionSessions = "sessions"

	keyAdvisor = "advisor"

	keyTerminalApp  = "terminalApp"
	keyRexPlacement = "rexPlacement"
	keyRexSession   = "rexSession"

	keyCloseFinished = "closeFinished"

	rexSessionEmpty = "sessions.rexSession is empty"

	rexSessionRefusal = rexSessionEmpty +
		": pick a Rex session, or set rexPlacement to " + PlaceConn

	// A key an earlier build read; no setting may name a program, so it is never read.
	retiredTerminalCommand = "terminalCommand"
)

// Sessions is where the sessions Conn starts open, and how they start.
type Sessions struct {
	Where          string `json:"where"`
	ResumeOnLaunch bool   `json:"resumeOnLaunch"`
	Advisor        string `json:"advisor"`
	TerminalApp    string `json:"terminalApp"`
	RexPlacement   string `json:"rexPlacement"`
	RexSession     string `json:"rexSession"`
	CloseFinished  bool   `json:"closeFinished"`
}

func sessionsDefaults() Sessions {
	return Sessions{
		Where: WhereInside, ResumeOnLaunch: true, Advisor: advisor.Default,
		TerminalApp: AppCmux, RexPlacement: PlaceConn, RexSession: "",
		CloseFinished: true,
	}
}

func wheres() []string { return []string{WhereInside, WhereTerminal, WhereCommand} }

func apps() []string { return []string{AppCmux, AppRex} }

func placements() []string { return []string{PlaceConn, PlaceSession} }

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

	value.ResumeOnLaunch = boolField(object, "resumeOnLaunch", value.ResumeOnLaunch,
		SectionSessions, found)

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
	value.CloseFinished = boolField(object, keyCloseFinished, value.CloseFinished, SectionSessions,
		found)

	if rexSessionUnpicked(value) {
		found.addf("%s: using %s", rexSessionEmpty, PlaceConn)

		value.RexPlacement = PlaceConn
	}

	return value
}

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

func validateSessions(object *js.Object, found *problems) Sessions {
	value := sessionsDefaults()

	value.Where = sessionChoice(object, "where", wheres(), WhereInside, found,
		"set it to "+orList(wheres()))

	value.ResumeOnLaunch = sessionSwitch(object, "resumeOnLaunch", value.ResumeOnLaunch, found)
	value.CloseFinished = sessionSwitch(object, keyCloseFinished, value.CloseFinished, found)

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

	// A key left out takes the saved value, so the pair is checked only when both are sent.
	_, placementPresent := object.Get(keyRexPlacement)
	sent, sessionPresent := object.Get(keyRexSession)

	if placementPresent && sessionPresent && sent == "" && rexSessionUnpicked(value) {
		found.addf("%s", rexSessionRefusal)
	}

	return value
}

func sessionSwitch(object *js.Object, key string, fallback bool, found *problems) bool {
	raw, present := object.Get(key)
	if !present {
		return fallback
	}

	on, isBool := raw.(bool)
	if !isBool {
		found.addf("sessions.%s %s is not true or false: set it to true or false", key, show(raw))
	}

	return on
}

func rexSessionUnpicked(value Sessions) bool {
	return value.RexPlacement == PlaceSession && value.RexSession == ""
}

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

func orList(options []string) string {
	last := len(options) - 1
	if last <= 0 {
		return strings.Join(options, "")
	}

	return strings.Join(options[:last], ", ") + " or " + options[last]
}

func advisorOf(raw any) (string, bool) {
	choice, isChoice := advisor.Of(raw)
	if !isChoice {
		return advisor.Default, false
	}

	return choice, true
}
