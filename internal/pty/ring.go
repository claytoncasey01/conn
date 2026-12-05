package pty

type ring struct {
	data    []byte
	limit   int
	start   int
	written uint64
}

const ringCapacityFirst = 64 << 10

const ringGrowth = 2

func newRing(limit int) ring {
	if limit <= 0 {
		panic("pty: a scrollback ring needs a limit above zero")
	}

	return ring{data: nil, limit: limit, start: 0, written: 0}
}

func (r *ring) write(chunk []byte) {
	r.written += uint64(len(chunk))

	if len(chunk) >= r.limit {
		r.reserve(r.limit)
		r.data = append(r.data[:0], chunk[len(chunk)-r.limit:]...)
		r.start = 0

		return
	}

	room := r.limit - len(r.data)
	if room > 0 {
		taken := min(room, len(chunk))
		r.reserve(len(r.data) + taken)
		r.data = append(r.data, chunk[:taken]...)
		chunk = chunk[taken:]
	}

	// The chunk is shorter than the limit, so this wraps at most once.
	for len(chunk) > 0 {
		copied := copy(r.data[r.start:], chunk)
		chunk = chunk[copied:]
		r.start = (r.start + copied) % r.limit
	}
}

func (r *ring) reserve(size int) {
	if size <= cap(r.data) {
		return
	}

	capacity := max(size, min(r.limit, max(ringCapacityFirst, ringGrowth*cap(r.data))))
	grown := make([]byte, len(r.data), capacity)
	copy(grown, r.data)
	r.data = grown
}

func (r *ring) contents() []byte {
	return r.contentsAfter(nil)
}

func (r *ring) contentsAfter(prefix []byte) []byte {
	out := make([]byte, 0, len(prefix)+len(r.data))
	out = append(out, prefix...)
	out = append(out, r.data[r.start:]...)

	return append(out, r.data[:r.start]...)
}

func (r *ring) windowStart() uint64 {
	return r.written - uint64(len(r.data))
}
