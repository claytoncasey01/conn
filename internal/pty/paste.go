package pty

import "bytes"

// A program inside a paste takes every key, Enter too, as text until the end marker.
const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// A marker is never repeated whole after a part of it, which a parser would not recover from.
func pasteClosingAfter(closing, attempted []byte, written int) []byte {
	state := closing
	from := 0

	for from < len(attempted) {
		start, marker := nextMarker(attempted[from:])
		if start < 0 {
			break
		}

		start += from
		if start >= written {
			break
		}

		end := start + len(marker)
		if end > written {
			return markerRest(marker, written-start)
		}

		state = nil
		if marker == pasteStart {
			state = []byte(pasteEnd)
		}

		from = end
	}

	return state
}

func nextMarker(data []byte) (int, string) {
	started := bytes.Index(data, []byte(pasteStart))
	ended := bytes.Index(data, []byte(pasteEnd))

	if started < 0 {
		return ended, pasteEnd
	}

	if ended < 0 {
		return started, pasteStart
	}

	if started < ended {
		return started, pasteStart
	}

	return ended, pasteEnd
}

func markerRest(marker string, done int) []byte {
	if marker == pasteEnd {
		return []byte(pasteEnd[done:])
	}

	return []byte(pasteStart[done:] + pasteEnd)
}
