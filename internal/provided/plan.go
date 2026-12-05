package provided

import "slices"

// Seen is an item and what the disk showed at its link's place.
type Seen struct {
	Item  Item
	State State
}

// AutoLinks are the agents to link at start: those with nothing in their place.
func AutoLinks(seen []Seen) []Item {
	links := []Item{}

	for _, one := range seen {
		if one.Item.Kind != KindAgent {
			continue
		}

		if one.State != StateOff {
			continue
		}

		links = append(links, one.Item)
	}

	return links
}

// LinkEntry is a link found in Claude's folder for a kind.
type LinkEntry struct {
	Path   string
	Name   string
	Target string
}

// StaleLinks are Conn's own links that no item answers for any more.
func StaleLinks(layout Layout, kind Kind, entries []LinkEntry, items []Item) []string {
	kept := []string{}

	for _, item := range items {
		if item.Kind == kind {
			kept = append(kept, copyName(item))
		}
	}

	stale := []string{}

	for _, entry := range entries {
		if !Inside(layout.CopiesDir(kind), entry.Target) {
			continue
		}

		if slices.Contains(kept, entry.Name) {
			continue
		}

		stale = append(stale, entry.Path)
	}

	return stale
}
