package myprs_test

import (
	"os"
	"path/filepath"
	"testing"

	recorded "github.com/claytoncasey01/conn/internal/answers"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/myprs"
)

const bPaste = "cd /wt && claude"

func TestBNamesThatReadAlikeNeverBlock(t *testing.T) {
	t.Parallel()

	world, tab, _ := bPolled(t,
		map[string]string{"org/web": "/clone/web", "org/web-12": "/clone/web-12"},
		pr(func(p *myprs.PR) { p.Repo, p.Number = "org/web", 12 }),
		pr(func(p *myprs.PR) {
			p.Repo, p.Number, p.URL = "org/web-12", 3, "https://github.com/org/web-12/pull/3"
		}),
	)
	bEqual(t, "web-12", bStart(t, tab, "org/web-12", 3, bSonnet).Code, 200)
	bEqual(t, "name", bLaunched(world)[0].Name, "self-web-12-3")
	bSessions(world, bLive("self-web-12-3", "/wt/self-web-12-3", "busy"))
	bEqual(t, "web", bStart(t, tab, "org/web", 12, bSonnet).Code, 200)
	bEqual(t, "launched", len(bLaunched(world)), 2)
	bEqual(t, "web-12 status", bRowOf(t, tab, "org/web-12").Status, "running")
	bEqual(t, "web status", bRowOf(t, tab, "org/web").Status, "idle")
}

func TestBSameNumberInTwoReposLaunchesSeparately(t *testing.T) {
	t.Parallel()

	world, tab, file := bPolled(t, map[string]string{"org/a": "/clone/a", "org/b": "/clone/b"},
		pr(func(p *myprs.PR) {
			p.Repo, p.Number, p.URL = "org/a", 5, "https://github.com/org/a/pull/5"
		}),
		pr(func(p *myprs.PR) {
			p.Repo, p.Number, p.URL = "org/b", 5, "https://github.com/org/b/pull/5"
		}),
	)
	bEqual(t, "a", bStart(t, tab, "org/a", 5, bSonnet).Code, 200)
	bEqual(t, "b", bStart(t, tab, "org/b", 5, bSonnet).Code, 200)

	launched := bLaunched(world)
	got := make([][]any, 0, len(launched))

	for _, launch := range launched {
		got = append(got, []any{launch.Repo, launch.Name, launch.RepoPath, launch.Round})
	}

	bEqual(t, "launched", got, [][]any{
		{"org/a", "self-a-5", "/clone/a", 1.0}, {"org/b", "self-b-5", "/clone/b", 1.0},
	})
	bEqual(t, "a saved", len(bLaunches(file, "org/a", 5)), 1)
	bEqual(t, "b saved", len(bLaunches(file, "org/b", 5)), 1)
}

func TestBCmuxFailureRecordsAManualRound(t *testing.T) {
	t.Parallel()

	world, tab, file := bPolled(t, nil, pr(func(p *myprs.PR) { p.HeadSha = "aaa111" }))
	bAnswer(world, myprs.LaunchResult{
		OK: false, Error: "cmux is not running", ManualCommand: bPaste,
		Worktree: "/wt/self-repo-7", HeadSha: "bbb222",
	})

	reply := bStart(t, tab, bRepo, 7, bSonnet)
	bEqual(t, "code", reply.Code, 200)
	bEqual(t, "body", bBody(reply),
		`{"ok":false,"error":"cmux is not running","manualCommand":"cd /wt && claude"}`)
	bEqual(t, "launches", string(js.Marshal(bLaunches(file, bRepo, 7))),
		`[{"at":1800000000000,"model":"sonnet","name":"self-repo-7",`+
			`"worktree":"/wt/self-repo-7","headSha":"bbb222","round":1,"armed":true,`+
			`"askedSha":null,"askedAt":null,"closedAt":null,"askTry":null,"manual":true}]`)

	row := bRow(t, tab)
	bEqual(t, "label", []any{row.Label, row.Round}, []any{"Re-review", 1.0})
	world.Advance(10 * bMin)
	bSessions(world, bLive("self-repo-7", "/wt/self-repo-7", "busy"))
	bEqual(t, "status", bRow(t, tab).Status, "running")

	again := bStart(t, tab, bRepo, 7, bSonnet)
	bEqual(t, "again", again.Code, 409)
	bContains(t, "again error", bError(again), "self-repo-7")
	bEqual(t, "launched", len(bLaunched(world)), 1)
}

func TestBRoundToPasteHoldsAPressFiveMinutes(t *testing.T) {
	t.Parallel()

	world, tab, _ := bPolled(t, nil, pr())
	bAnswer(world, myprs.LaunchResult{
		OK: false, Error: "cmux is not running", ManualCommand: bPaste,
		Worktree: "/wt/self-repo-7", HeadSha: "abc",
	})
	bStart(t, tab, bRepo, 7, bSonnet)
	world.Advance(5*bMin - 1)

	reply := bStart(t, tab, bRepo, 7, bSonnet)
	bEqual(t, "code", reply.Code, 409)
	bContains(t, "error", bError(reply), "paste")
	world.Advance(1)
	world.Change(func(w *World) { w.LaunchResult = nil })

	reply = bStart(t, tab, bRepo, 7, bSonnet)
	bEqual(t, "after", []any{reply.Code, bBody(reply)},
		[]any{200, `{"ok":true,"name":"self-repo-7-2"}`})
}

func TestBAStartAnswersTheNoteOfWhereItOpened(t *testing.T) {
	t.Parallel()

	for _, each := range recorded.Load(t, "sessions/startnote.json", "myprs") {
		note := recorded.String(t, each, 0)

		t.Run(note, func(t *testing.T) {
			t.Parallel()

			world, tab, _ := bPolled(t, nil, pr())
			bAnswer(world, myprs.LaunchResult{
				OK: true, Worktree: "/wt/self-repo-7", HeadSha: "abc", Error: "",
				ManualCommand: "", Note: note,
			})

			recorded.Check(t, each, bStart(t, tab, bRepo, 7, bSonnet).Body)
		})
	}
}

func TestBLaunchFailureWithoutACommandRecordsNothing(t *testing.T) {
	t.Parallel()

	world, tab, file := bPolled(t, nil, pr())
	bAnswer(world, myprs.LaunchResult{
		OK: false, Error: "git said no", ManualCommand: "", Worktree: "", HeadSha: "",
	})
	bEqual(t, "body", bBody(bStart(t, tab, bRepo, 7, bSonnet)),
		`{"ok":false,"error":"git said no"}`)
	bEqual(t, "launches", len(bLaunches(file, bRepo, 7)), 0)
	bEqual(t, "label", bRow(t, tab).Label, "Self-review")
	bAnswer(world, myprs.LaunchResult{
		OK: false, Error: "cmux is not running", ManualCommand: bPaste, Worktree: "",
		HeadSha: "",
	})

	command, _ := bStart(t, tab, bRepo, 7, bSonnet).Body.Get("manualCommand")
	bEqual(t, "manualCommand", command, bPaste)
	bEqual(t, "launches after", len(bLaunches(file, bRepo, 7)), 0)
	world.Change(func(w *World) { w.LaunchResult = nil })
	bEqual(t, "next", bStart(t, tab, bRepo, 7, bSonnet).Code, 200)

	launched := bLaunched(world)
	bEqual(t, "launched", len(launched), 3)
	bEqual(t, "round", launched[2].Round, 1.0)
}

func TestBSessionOfARoundInItsFolderRefusesAPress(t *testing.T) {
	t.Parallel()

	world, tab, _ := bPolled(t, nil, pr())

	folder, err := myprs.Folder("/data", bRepo, 7)
	if err != nil {
		t.Fatal(err)
	}

	bSessions(world, bLive("self-repo-7-3", folder+"/clone", "busy"))

	reply := bStart(t, tab, bRepo, 7, bSonnet)
	bEqual(t, "code", reply.Code, 409)
	bContains(t, "error", bError(reply), "self-repo-7-3")
	bEqual(t, "calls", bCounts(world), [2]int{0, 0})

	row := bRow(t, tab)
	bEqual(t, "row", []any{row.Status, row.CanStart}, []any{"running", false})

	others := []struct{ name, cwd string }{
		{"self-repo-70", folder + "/clone"},
		{"self-repo-7-x", folder + "/clone"},
		{"self-repo-7", folder + "-2/clone"},
		{"self-repo-7", "/elsewhere"},
	}
	for _, other := range others {
		bSessions(world, bLive(other.name, other.cwd, "busy"))
		bEqual(t, other.name+" in "+other.cwd, bRow(t, tab).Status, "idle")
	}

	bSessions(world)
	bEqual(t, "free", bStart(t, tab, bRepo, 7, bSonnet).Code, 200)
}

func TestBSessionInTheFolderFoundThroughALinkedDataFolder(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	realData := filepath.Join(dir, "rounds-real-data")
	linked := filepath.Join(dir, "rounds-linked-data")

	folder, err := myprs.Folder(realData, bRepo, 7)
	if err != nil {
		t.Fatal(err)
	}

	err = os.MkdirAll(filepath.Join(folder, "clone"), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink(realData, linked)
	if err != nil {
		t.Fatal(err)
	}

	world := newWorld(t, pr())
	deps := world.Deps(bFile(t))
	deps.DataDir = linked
	tab := bNew(deps)
	tick(tab)
	bSessions(world, bLive("self-repo-7", filepath.Join(folder, "clone"), "busy"))
	bEqual(t, "code", bStart(t, tab, bRepo, 7, bSonnet).Code, 409)
	bEqual(t, "launched", len(bLaunched(world)), 0)
}

func TestBLaunchErrorRepliesAndFreesThePR(t *testing.T) {
	t.Parallel()

	world, tab, file := bPolled(t, nil, pr())
	bAnswer(world, myprs.LaunchResult{
		OK: false, Error: "boom", ManualCommand: "", Worktree: "", HeadSha: "",
	})

	reply := bStart(t, tab, bRepo, 7, bSonnet)
	bEqual(t, "code", reply.Code, 200)

	ok, _ := reply.Body.Get("ok")
	bEqual(t, "ok", ok, false)
	bContains(t, "error", bError(reply), "boom")
	bEqual(t, "launches", len(bLaunches(file, bRepo, 7)), 0)
	world.Change(func(w *World) { w.LaunchResult = nil })
	bEqual(t, "next", bStart(t, tab, bRepo, 7, bSonnet).Code, 200)
}

func TestBLabelFlipsAndRowRunsWhileItsSessionIsLive(t *testing.T) {
	t.Parallel()

	world, tab, _ := bPolled(t, nil, pr())
	bEqual(t, "label", bRow(t, tab).Label, "Self-review")
	bStart(t, tab, bRepo, 7, bSonnet)

	row := bRow(t, tab)
	bEqual(t, "after", []any{row.Label, row.Round, row.Status}, []any{"Re-review", 1.0, "idle"})
	bSessions(world, bLive("self-repo-7", "/wt/self-repo-7", "busy"))

	row = bRow(t, tab)
	bEqual(t, "live", []any{row.Status, row.CanStart}, []any{"running", false})
	reason, _ := bOpt(row.Reason).(string)
	bContains(t, "reason", reason, "running")
}

func TestBDryPressChecksItsInputAndNeverLaunches(t *testing.T) {
	t.Parallel()

	world, tab, _ := bPolled(t, nil, pr())
	tab.SetDeps(func(deps *myprs.Deps) { deps.Config.Dry = true })
	bEqual(t, "gold", bStart(t, tab, bRepo, 7, "gold").Code, 400)

	reply := bStart(t, tab, bRepo, 7, bSonnet)
	bEqual(t, "dry", []any{reply.Code, bBody(reply)}, []any{200, `{"ok":true,"dry":true}`})
	tab.SetDeps(func(deps *myprs.Deps) { deps.Config.Dry = false })
	bEqual(t, "calls", bCounts(world), [2]int{0, 0})
	bEqual(t, "label", bRow(t, tab).Label, "Self-review")
}
