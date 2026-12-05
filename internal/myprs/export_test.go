package myprs

func (m *MyPrs) SetDeps(change func(deps *Deps)) {
	m.mu.Lock()
	defer m.mu.Unlock()

	change(&m.deps)
}

func (m *MyPrs) Seen(launch *Launch) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.seen[launch]
}

func (m *MyPrs) WithFile(change func(file *File)) {
	m.mu.Lock()
	defer m.mu.Unlock()

	change(m.file)
}

const NoCut = noCut
