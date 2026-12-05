package update

import (
	"context"
	"time"
)

// Event is what one check found and why it ran.
type Event struct {
	Result Result
	Manual bool
	Fresh  bool
}

// Deps is everything Run touches outside itself.
type Deps struct {
	Current string
	Fetch   func(ctx context.Context) (string, error)
	// GitHub names a release as latest when it is published, before its app is attached.
	AppAttached func(ctx context.Context, tag string) (bool, error)
	After       func(d time.Duration) <-chan time.Time
	Asked       <-chan struct{}
	// Report must return promptly: Run cannot return while it blocks.
	Report func(Event)
}

type checker struct {
	deps      Deps
	versioned bool
	told      string
}

// Run checks for a newer release now and then, and at once whenever Asked fires, until ctx ends.
func Run(ctx context.Context, deps Deps) {
	requireDeps(deps)

	_, err := parse(deps.Current)
	state := checker{deps: deps, versioned: err == nil, told: ""}

	// A nil channel never fires, which is how a build with no version never checks by itself.
	var automatic <-chan time.Time
	if state.versioned {
		automatic = deps.After(startDelay)
	}

	for {
		// A done context wins over a timer or an ask that fired at the same moment.
		if ctx.Err() != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-automatic:
			state.check(ctx, false)

			automatic = deps.After(checkEvery)
		case <-deps.Asked:
			state.check(ctx, true)
		}
	}
}

func requireDeps(deps Deps) {
	missing := []struct {
		name    string
		missing bool
	}{
		{"Fetch", deps.Fetch == nil},
		{"AppAttached", deps.AppAttached == nil},
		{"After", deps.After == nil},
		{"Report", deps.Report == nil},
	}

	for _, dep := range missing {
		if dep.missing {
			panic("update.Run: Deps." + dep.name + " is not set")
		}
	}
}

func (state *checker) check(ctx context.Context, manual bool) {
	result := state.read(ctx)

	if ctx.Err() != nil {
		return
	}

	fresh := state.fresh(result, manual)
	state.deps.Report(Event{Result: result, Manual: manual, Fresh: fresh})
}

func (state *checker) read(ctx context.Context) Result {
	if !state.versioned {
		return Result{Kind: Unchecked, Latest: "", Err: nil}
	}

	latest, err := state.deps.Fetch(ctx)

	result := evaluate(state.deps.Current, latest, err)
	if result.Kind != Available {
		return result
	}

	attached, err := state.deps.AppAttached(ctx, result.Latest)

	return withApp(result, attached, err)
}

func (state *checker) fresh(result Result, manual bool) bool {
	if result.Kind != Available {
		return manual
	}

	news := state.told == ""
	if !news {
		news = newer(state.told, result.Latest)
	}

	if news {
		state.told = result.Latest
	}

	if manual {
		return true
	}

	return news
}
