package sessions

import (
	"bytes"
	"encoding/binary"
	"strings"
)

const argcBytes = 4

// The kern.procargs2 record is argc, the executable's path, NUL padding, arguments, environment.
func procArgsEnvironment(raw []byte) ([]string, bool) {
	if len(raw) < argcBytes {
		return nil, false
	}

	argc := int(binary.LittleEndian.Uint32(raw[:argcBytes]))
	area := raw[argcBytes:]

	pathEnd := bytes.IndexByte(area, 0)
	if pathEnd < 0 {
		return nil, false
	}

	start := alignedPast(pathEnd + 1)
	if start > len(area) {
		return nil, false
	}

	if bytes.ContainsFunc(area[pathEnd:start], func(char rune) bool { return char != 0 }) {
		return nil, false
	}

	fields := bytes.Split(area[start:], []byte{0})
	if argc > len(fields) {
		return nil, false
	}

	var environment []string

	for _, entry := range fields[argc:] {
		if len(entry) == 0 {
			break
		}

		environment = append(environment, string(entry))
	}

	return environment, true
}

const pointerBytes = 8

func alignedPast(offset int) int {
	return (offset + pointerBytes - 1) / pointerBytes * pointerBytes
}

func environmentValue(environment []string, name string) (string, bool) {
	for _, entry := range environment {
		value, found := strings.CutPrefix(entry, name+"=")
		if found {
			return value, true
		}
	}

	return "", false
}
