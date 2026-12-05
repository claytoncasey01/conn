package reviews

func (r *Reviews) BForgetPids() {
	r.mu.Lock()
	defer r.mu.Unlock()

	clear(r.seenPid)
}

func (r *Reviews) BIdleCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.idleSince)
}

func (r *Reviews) BLookCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.nextLook)
}
