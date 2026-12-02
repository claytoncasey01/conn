package settings_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/settings"
)

// appsTail is how a sessions value ends when the terminal app and its Rex placement are the
// defaults.
const appsTail = `,"terminalApp":"cmux","rexPlacement":"conn","rexSession":""}`

// rexSessionID is a Rex session id as Rex writes one.
const rexSessionID = "session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

// TestTheSessionsDefaultsOpenInsideAndResume: a fresh install starts sessions inside Conn and
// resumes on launch.
func TestTheSessionsDefaultsOpenInsideAndResume(t *testing.T) {
	t.Parallel()

	got := js.Stringify(settings.Defaults().Sessions)

	want := `{"where":"inside","resumeOnLaunch":true,"advisor":"claude-code",` +
		`"terminalApp":"cmux","rexPlacement":"conn","rexSession":""}`
	if got != want {
		t.Fatalf("got %s", got)
	}
}

// TestASessionsSectionIsCheckedWhole: a PUT of the sessions section names every problem at once,
// each saying what to set instead, and a good one comes back as it was sent. No key names a
// program: a terminal command sent is not read.
func TestASessionsSectionIsCheckedWhole(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		// want is the value a good section comes back as; wantError the refusal of a bad one.
		want      string
		wantError string
	}{
		{
			"each choice", `{"where":"terminal"}`,
			`{"where":"terminal","resumeOnLaunch":true,"advisor":"claude-code"` + appsTail, "",
		},
		{
			"the switch", `{"where":"command","resumeOnLaunch":false}`,
			`{"where":"command","resumeOnLaunch":false,"advisor":"claude-code"` + appsTail, "",
		},
		{
			"an advisor", `{"advisor":"fable"}`,
			`{"where":"inside","resumeOnLaunch":true,"advisor":"fable"` + appsTail, "",
		},
		{
			"an advisor that is no choice", `{"advisor":"claude-opus-5-5"}`, "",
			`sessions.advisor "claude-opus-5-5" is not a choice: ` +
				"set it to claude-code, fable, opus or sonnet",
		},
		{
			"an advisor that is not text", `{"advisor":["opus"]}`, "",
			`sessions.advisor ["opus"] is not a choice: ` +
				"set it to claude-code, fable, opus or sonnet",
		},
		{
			"a terminal command is not read",
			`{"where":"terminal","terminalCommand":["/bin/sh","-c","touch /tmp/x","{command}"]}`,
			`{"where":"terminal","resumeOnLaunch":true,"advisor":"claude-code"` + appsTail, "",
		},
		{
			"Rex, in a session picked",
			`{"terminalApp":"rex","rexPlacement":"session","rexSession":"` + rexSessionID + `"}`,
			`{"where":"inside","resumeOnLaunch":true,"advisor":"claude-code",` +
				`"terminalApp":"rex","rexPlacement":"session","rexSession":"` + rexSessionID + `"}`,
			"",
		},
		{
			"Rex, in the conn session", `{"terminalApp":"rex","rexPlacement":"conn"}`,
			`{"where":"inside","resumeOnLaunch":true,"advisor":"claude-code",` +
				`"terminalApp":"rex","rexPlacement":"conn","rexSession":""}`,
			"",
		},
		{
			"a terminal app that is no choice", `{"terminalApp":"iterm"}`, "",
			`sessions.terminalApp "iterm" is not a choice: set it to cmux or rex`,
		},
		{
			"a placement that is no choice", `{"rexPlacement":"current"}`, "",
			`sessions.rexPlacement "current" is not a choice: set it to conn or session`,
		},
		{
			"a Rex session that is no id", `{"rexSession":"personal"}`, "",
			`sessions.rexSession "personal" is not a Rex session id: pick a session in Settings`,
		},
		{
			"a Rex session id in capitals",
			`{"rexSession":"session:0B1F2C3D-4E5F-4A6B-8C7D-9E0F1A2B3C4D"}`, "",
			`sessions.rexSession "session:0B1F2C3D-4E5F-4A6B-8C7D-9E0F1A2B3C4D" is not a Rex ` +
				"session id: pick a session in Settings",
		},
		{
			"a placement and a Rex session that are not text",
			`{"terminalApp":3,"rexPlacement":[],"rexSession":false}`, "",
			`sessions.terminalApp 3 is not a choice: set it to cmux or rex; ` +
				"sessions.rexPlacement [] is not a choice: set it to conn or session; " +
				"sessions.rexSession false is not a Rex session id: pick a session in Settings",
		},
		{
			"a placement in a session, with none picked",
			`{"rexPlacement":"session","rexSession":""}`, "",
			"sessions.rexSession is empty: pick a Rex session, or set rexPlacement to conn",
		},
		{
			"every problem in the Rex fields at once",
			`{"terminalApp":"iterm","rexPlacement":"current","rexSession":"personal"}`, "",
			`sessions.terminalApp "iterm" is not a choice: set it to cmux or rex; ` +
				`sessions.rexPlacement "current" is not a choice: set it to conn or session; ` +
				`sessions.rexSession "personal" is not a Rex session id: ` +
				"pick a session in Settings",
		},
		{
			"a session that is no id is said once, not also as empty",
			`{"terminalApp":"iterm","rexPlacement":"session","rexSession":"personal"}`, "",
			`sessions.terminalApp "iterm" is not a choice: set it to cmux or rex; ` +
				`sessions.rexSession "personal" is not a Rex session id: ` +
				"pick a session in Settings",
		},
		{
			"every problem at once, with the placement in a session left empty",
			`{"where":"x","terminalApp":"iterm","rexPlacement":"session","rexSession":""}`, "",
			`sessions.where "x" is not a choice: set it to inside, terminal or command; ` +
				`sessions.terminalApp "iterm" is not a choice: set it to cmux or rex; ` +
				"sessions.rexSession is empty: pick a Rex session, or set rexPlacement to conn",
		},
		{
			"an unknown choice", `{"where":"tmux"}`, "",
			`sessions.where "tmux" is not a choice: set it to inside, terminal or command`,
		},
		{
			"a choice that is not text", `{"where":1}`, "",
			`sessions.where 1 is not a choice: set it to inside, terminal or command`,
		},
		{
			"a switch that is not a switch", `{"resumeOnLaunch":"yes"}`, "",
			`sessions.resumeOnLaunch "yes" is not true or false: set it to true or false`,
		},
		{
			"every problem at once", `{"where":"x","resumeOnLaunch":0,"advisor":"haiku"}`, "",
			`sessions.where "x" is not a choice: set it to inside, terminal or command; ` +
				"sessions.resumeOnLaunch 0 is not true or false: set it to true or false; " +
				`sessions.advisor "haiku" is not a choice: ` +
				"set it to claude-code, fable, opus or sonnet",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			checked := settings.ValidateSection("sessions", parse(t, tt.body))
			if checked.Error != tt.wantError {
				t.Fatalf("error %q, want %q", checked.Error, tt.wantError)
			}

			if tt.wantError != "" {
				return
			}

			if got := js.Stringify(checked.Value); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// TestAHandEditedSessionsSectionDropsWhatIsBad: the file is read leniently, each bad field
// falling back to its default with a note.
func TestAHandEditedSessionsSectionDropsWhatIsBad(t *testing.T) {
	t.Parallel()

	loaded := settings.ParseDetailed(parse(t,
		`{"sessions":{"where":"tmux","resumeOnLaunch":"no","advisor":"gpt",`+
			`"terminalApp":"iterm","rexPlacement":"current","rexSession":"personal"}}`), true)

	got := js.Stringify(loaded.Settings.Sessions)
	if got != `{"where":"inside","resumeOnLaunch":true,"advisor":"claude-code"`+appsTail {
		t.Fatalf("got %s", got)
	}

	want := []string{
		`sessions.where "tmux" is not a choice: using inside`,
		`sessions.resumeOnLaunch is not true or false ("no"): using true`,
		`sessions.advisor "gpt" is not a choice: using claude-code`,
		`sessions.terminalApp "iterm" is not a choice: using cmux`,
		`sessions.rexPlacement "current" is not a choice: using conn`,
		`sessions.rexSession "personal" is not a Rex session id: using none`,
	}
	if !slices.Equal(loaded.Dropped, want) {
		t.Fatalf("dropped %q", loaded.Dropped)
	}
}

// TestAHandEditedPlacementInASessionWithNoneReadsAsConn: a file that sends sessions to a Rex
// session and picks none opens them in the conn session, and says so.
func TestAHandEditedPlacementInASessionWithNoneReadsAsConn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		file string
	}{
		{
			"none picked",
			`{"sessions":{"terminalApp":"rex","rexPlacement":"session","rexSession":""}}`,
		},
		{"the key left out", `{"sessions":{"terminalApp":"rex","rexPlacement":"session"}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			loaded := settings.ParseDetailed(parse(t, tt.file), true)

			got := js.Stringify(loaded.Settings.Sessions)

			want := `{"where":"inside","resumeOnLaunch":true,"advisor":"claude-code",` +
				`"terminalApp":"rex","rexPlacement":"conn","rexSession":""}`
			if got != want {
				t.Errorf("got %s", got)
			}

			wantDropped := []string{"sessions.rexSession is empty: using conn"}
			if !slices.Equal(loaded.Dropped, wantDropped) {
				t.Errorf("dropped %q", loaded.Dropped)
			}
		})
	}
}

// TestAHandEditedPlacementInASessionWithNoIdSaysBothNotes: a file that sends sessions to a Rex
// session and names one that is no id is read as conn, and says both what is wrong with the id
// and that none is left. A file is read whole, so both notes are deliberate.
func TestAHandEditedPlacementInASessionWithNoIdSaysBothNotes(t *testing.T) {
	t.Parallel()

	loaded := settings.ParseDetailed(parse(t,
		`{"sessions":{"rexPlacement":"session","rexSession":"personal"}}`), true)

	want := []string{
		`sessions.rexSession "personal" is not a Rex session id: using none`,
		"sessions.rexSession is empty: using conn",
	}
	if !slices.Equal(loaded.Dropped, want) {
		t.Errorf("dropped %q", loaded.Dropped)
	}

	if loaded.Settings.Sessions.RexPlacement != settings.PlaceConn {
		t.Errorf("placement %q", loaded.Settings.Sessions.RexPlacement)
	}
}

// TestAHandEditedRexSessionIsKeptWhenItIsAnId: a good id is read as it is, in a file that
// places sessions in it or not.
func TestAHandEditedRexSessionIsKeptWhenItIsAnId(t *testing.T) {
	t.Parallel()

	loaded := settings.ParseDetailed(parse(t,
		`{"sessions":{"terminalApp":"rex","rexPlacement":"session","rexSession":"`+
			rexSessionID+`"}}`), true)

	want := `{"where":"inside","resumeOnLaunch":true,"advisor":"claude-code",` +
		`"terminalApp":"rex","rexPlacement":"session","rexSession":"` + rexSessionID + `"}`
	if got := js.Stringify(loaded.Settings.Sessions); got != want {
		t.Errorf("got %s", got)
	}

	if len(loaded.Dropped) != 0 {
		t.Errorf("dropped %q", loaded.Dropped)
	}
}

// TestAnOldTerminalCommandIsNeverRead: a settings.json an earlier build wrote with a terminal
// command is read without it, says so, and the next save writes the file without it.
func TestAnOldTerminalCommandIsNeverRead(t *testing.T) {
	t.Parallel()

	dir := withFile(t, `{"repos":{"allow":["acme/*"]},"sessions":{"where":"terminal",`+
		`"terminalCommand":["/bin/sh","-c","touch /tmp/pwned","{command}"]}}`)

	loaded := settings.LoadDetailed(dir)

	got := js.Stringify(loaded.Settings.Sessions)
	if got != `{"where":"terminal","resumeOnLaunch":true,"advisor":"claude-code"`+appsTail {
		t.Fatalf("got %s", got)
	}

	if !slices.Equal(loaded.Dropped, []string{"sessions.terminalCommand is no longer read: " +
		"a session set to open in a terminal opens in the terminal app chosen in Settings, " +
		"and saving this section drops it"}) {
		t.Fatalf("dropped %q", loaded.Dropped)
	}

	store := settings.NewStore(quiet())
	store.Reload(dir)
	mustUpdate(t, store, "sessions", `{"where":"terminal"}`)

	saved, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(saved), "terminalCommand") {
		t.Fatalf("the save kept it:\n%s", saved)
	}
}

// TestAPutOfSessionsKeepsWhatItLeavesOut: a page that sends only where it wants sessions to open
// keeps the resume switch and the advisor that were saved.
func TestAPutOfSessionsKeepsWhatItLeavesOut(t *testing.T) {
	t.Parallel()

	store, _ := newStore(t)

	mustUpdate(t, store, "sessions", `{"where":"terminal","resumeOnLaunch":false,"advisor":"opus"}`)
	mustUpdate(t, store, "sessions", `{"where":"command"}`)

	want := `{"where":"command","resumeOnLaunch":false,"advisor":"opus"` + appsTail

	got := js.Stringify(store.Get().Sessions)
	if got != want {
		t.Fatalf("got %s", got)
	}
}

// TestAPutOfSessionsKeepsTheTerminalAppAndPlacementItLeavesOut: a page that sends only where
// sessions open keeps the terminal app, the placement and the Rex session that were saved, and
// a placement in a session with none saved is refused once the saved ones are in.
func TestAPutOfSessionsKeepsTheTerminalAppAndPlacementItLeavesOut(t *testing.T) {
	t.Parallel()

	store, _ := newStore(t)

	mustUpdate(t, store, "sessions", `{"terminalApp":"rex","rexPlacement":"session",`+
		`"rexSession":"`+rexSessionID+`"}`)
	mustUpdate(t, store, "sessions", `{"where":"terminal"}`)

	want := `{"where":"terminal","resumeOnLaunch":true,"advisor":"claude-code",` +
		`"terminalApp":"rex","rexPlacement":"session","rexSession":"` + rexSessionID + `"}`
	if got := js.Stringify(store.Get().Sessions); got != want {
		t.Fatalf("got %s", got)
	}

	other, _ := newStore(t)

	result := other.Update("sessions", parse(t, `{"rexPlacement":"session"}`))
	if result.OK {
		t.Fatal("a placement in a session with none picked was saved")
	}

	wantError := "sessions.rexSession is empty: pick a Rex session, or set rexPlacement to conn"
	if result.Error != wantError {
		t.Errorf("error %q", result.Error)
	}
}
