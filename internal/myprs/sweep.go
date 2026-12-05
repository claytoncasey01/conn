package myprs

import (
	"slices"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/reviews"
)

func (m *MyPrs) startSweep(gone []keyedEntry) {
	for _, one := range gone {
		m.sweepQueue.Set(one.key, one.entry)
	}

	if m.sweeping {
		return
	}

	m.sweeping = true

	m.spawn(func() {
		defer func() { m.sweeping = false }()

		m.sweep()
	})
}

func (m *MyPrs) sweep() {
	for m.sweepQueue.Len() > 0 {
		batch := make([]keyedEntry, 0, m.sweepQueue.Len())

		for _, key := range m.sweepQueue.Keys() {
			entry, _ := m.sweepQueue.Get(key)
			batch = append(batch, keyedEntry{key: key, entry: entry})
		}

		m.sweepQueue = js.NewMap[*Entry]()

		for _, one := range batch {
			m.sweepEntry(one.key, one.entry)
		}
	}
}

func (m *MyPrs) sweepEntry(key string, entry *Entry) {
	if m.prs.Has(key) {
		return
	}

	repo := repoOfKey(key)
	todo, paths := m.unswept(entry)

	for _, path := range paths {
		settled, err := m.sweepOne(key, repo, path)
		if err != nil {
			why := message(err)
			if m.sweepFailed[path] != why {
				m.logf("myprs: could not remove the worktree %s", why)
			}

			m.sweepFailed[path] = why

			continue
		}

		if settled {
			for _, launch := range todo {
				if launch.Worktree == path {
					m.swept[launch] = true
				}
			}
		}

		delete(m.sweepFailed, path)
	}
}

func (m *MyPrs) unswept(entry *Entry) ([]*Launch, []string) {
	todo := []*Launch{}
	paths := []string{}

	for _, launch := range entry.Launches {
		if m.swept[launch] {
			continue
		}

		todo = append(todo, launch)

		if !slices.Contains(paths, launch.Worktree) {
			paths = append(paths, launch.Worktree)
		}
	}

	return todo, paths
}

func (m *MyPrs) sweepOne(key, repo, path string) (bool, error) {
	if !m.owned(path) {
		return true, nil
	}

	if !m.deps.Exists(path) {
		return true, nil
	}

	clone := m.deps.CloneFor(repo)
	if clone == "" {
		return false, nil
	}

	if m.busy(key, path) {
		return false, nil
	}

	var (
		status string
		err    error
	)

	m.outside(func() {
		status, err = m.deps.Git(m.ctx, []string{"status", "--porcelain"}, path, gitClean)
	})

	if err != nil {
		return false, err
	}

	if js.Trim(status) != "" {
		return false, nil
	}

	if m.busy(key, path) {
		return false, nil
	}

	m.outside(func() {
		_, err = m.deps.Git(m.ctx, []string{"worktree", "remove", path}, clone, gitClean)
	})

	if err != nil {
		return false, err
	}

	return true, nil
}

func (m *MyPrs) busy(key, path string) bool {
	if m.prs.Has(key) {
		return true
	}

	if m.starting[key] {
		return true
	}

	folder := reviews.Real(path)

	for _, session := range m.deps.Sessions() {
		if reviews.Within(reviews.Real(session.Cwd), folder) {
			return true
		}
	}

	return false
}
