// Package themecmd is `conn theme check` and `conn theme index`.
package themecmd

import (
	"bytes"
	"io"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/gallery"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/theme"
	"github.com/claytoncasey01/conn/internal/themes"
)

const (
	maxShownUnits = 40
	kibibyte      = 1024
)

var plainName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

func quoted(name string) string {
	if plainName.MatchString(name) {
		return name
	}

	return js.QuoteClip(name, maxShownUnits)
}

func kb(size int) string { return strconv.Itoa(size/kibibyte) + " KB" }

// IO is where the commands print and what they read.
type IO struct {
	Out        io.Writer
	Err        io.Writer
	Builtin    themes.Shelf
	BuiltinDir string
	User       string
	Write      func(path string, data []byte) error
}

func (o IO) out(line string) { _, _ = io.WriteString(o.Out, line+"\n") }

func (o IO) err(line string) { _, _ = io.WriteString(o.Err, line+"\n") }

type checked struct {
	manifest theme.Manifest
	bytes    []byte
	problems []string
}

func checkGalleryFolder(shelf themes.Shelf, name string, base themes.Base) checked {
	bad := func(problems ...string) checked { return checked{problems: problems} }

	if !gallery.IsID(name) {
		return bad("folder name must be 1 to 40 characters of a-z, 0-9 and -, not starting with -")
	}

	problem := shelf.FolderProblem(name)
	if problem != "" {
		return bad(problem)
	}

	extra := extraFiles(shelf, name)
	if len(extra) > 0 {
		return bad(extra...)
	}

	data, why := shelf.Read(name, themes.ManifestFile, theme.MaxManifestBytes)
	if why != themes.Read {
		return bad(galleryManifestProblem(why))
	}

	problem = encodingProblem(data)
	if problem != "" {
		return bad(problem)
	}

	context := theme.Context{Source: theme.SourceGallery, BuiltinIDs: base.IDs}

	manifest, problems := theme.CheckTheme(string(data), context, &base.Fallback)
	if len(problems) > 0 {
		return bad(problems...)
	}

	if manifest.ID != name {
		return bad("folder " + js.Stringify(name) + " does not match the manifest id " +
			js.Stringify(manifest.ID))
	}

	return checked{manifest: manifest, bytes: data, problems: nil}
}

func extraFiles(shelf themes.Shelf, name string) []string {
	entries, err := shelf.Entries(name)
	if err != nil {
		return []string{"folder could not be read"}
	}

	slices.Sort(entries)

	extra := []string{}

	for _, entry := range entries {
		if entry != themes.ManifestFile {
			extra = append(extra, quoted(entry)+
				" is not allowed (a gallery theme is theme.json alone)")
		}
	}

	return extra
}

func encodingProblem(data []byte) string {
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		return "theme.json starts with a byte order mark; save it as UTF-8 without one"
	}

	if !utf8.Valid(data) {
		return "theme.json is not valid UTF-8"
	}

	return ""
}

func galleryManifestProblem(why themes.Why) string {
	switch why {
	case themes.Missing:
		return "theme.json is missing"
	case themes.TooBig:
		return "theme.json is larger than " + kb(theme.MaxManifestBytes)
	case themes.NotFile:
		return "theme.json is not a regular file, so it was not read"
	case themes.Read, themes.Unreadable:
	}

	return "theme.json could not be read"
}
