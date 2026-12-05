package hosted

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	temporaryPattern             = ".hosted-*.json"
	fileMode         os.FileMode = 0o600
	// RefusedSuffix names, after FileName, where a record file Read refused is set aside.
	RefusedSuffix    = ".refused"
	maxFolderEntries = 1024
)

type file struct {
	Version  int      `json:"version"`
	Sessions []Record `json:"sessions"`
}

// Write replaces the record in dir with records, atomically.
func Write(dir string, records []Record) error {
	err := checkAll(records)
	if err != nil {
		return fmt.Errorf("writing the hosted sessions: %w", err)
	}

	sessions := records
	if sessions == nil {
		sessions = []Record{}
	}

	text, err := json.Marshal(file{Version: fileVersion, Sessions: sessions})
	if err != nil {
		return fmt.Errorf("writing the hosted sessions: %w", err)
	}

	text = append(text, '\n')

	// JSON writes some bytes longer than they are, so a record in bounds can read back out of them.
	err = readsBack(text)
	if err != nil {
		return fmt.Errorf("writing the hosted sessions: %w", err)
	}

	temporary, err := writeTemporary(dir, text)
	if err != nil {
		return fmt.Errorf("writing the hosted sessions: %w", err)
	}

	path := filepath.Join(dir, FileName)

	err = os.Rename(temporary, path)
	if err != nil {
		_ = os.Remove(temporary)

		return fmt.Errorf("writing the hosted sessions: replacing %s: %w", path, renameCause(err))
	}

	// Flushing the folder makes the rename last through a power loss.
	err = syncFolder(dir)
	if err != nil {
		return fmt.Errorf("writing the hosted sessions: %w", err)
	}

	return nil
}

func syncFolder(dir string) error {
	folder, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("opening %s: %w", dir, err)
	}

	err = folder.Sync()
	closeErr := folder.Close()

	err = errors.Join(err, closeErr)
	if err != nil {
		return fmt.Errorf("flushing %s: %w", dir, err)
	}

	return nil
}

// SetAside moves a record file Read refused out of the way, so the next record does not destroy it.
func SetAside(dir string) error {
	path := filepath.Join(dir, FileName)

	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("setting the refused record aside: %w", err)
	}

	if !settable(info.Mode()) {
		return nil
	}

	err = os.Rename(path, path+RefusedSuffix)
	if err != nil {
		return fmt.Errorf("setting the refused record aside: %w", err)
	}

	return nil
}

func settable(mode os.FileMode) bool {
	if mode.IsRegular() {
		return true
	}

	return mode&os.ModeSymlink != 0
}

// RemoveTemporaries removes the temporary files of writes a crash cut short from dir.
func RemoveTemporaries(dir string) error {
	folder, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("removing temporary records: %w", err)
	}

	entries, err := folder.ReadDir(maxFolderEntries)
	_ = folder.Close()

	if err != nil {
		if !errors.Is(err, io.EOF) {
			return fmt.Errorf("removing temporary records: %w", err)
		}
	}

	var problems []error

	for _, entry := range entries {
		if !isTemporary(entry) {
			continue
		}

		problems = append(problems, os.Remove(filepath.Join(dir, entry.Name())))
	}

	err = errors.Join(problems...)
	if err != nil {
		return fmt.Errorf("removing temporary records: %w", err)
	}

	return nil
}

func isTemporary(entry os.DirEntry) bool {
	if !entry.Type().IsRegular() {
		return false
	}

	matched, err := filepath.Match(temporaryPattern, entry.Name())
	if err != nil {
		return false
	}

	return matched
}

func checkWritable(record Record) error {
	err := CheckRecord(record)
	if err != nil {
		return err
	}

	written, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBadRecord, err)
	}

	if len(written) > maxRecordBytes {
		return fmt.Errorf("%w: it is written in %d bytes, more than %d", ErrBadRecord,
			len(written), maxRecordBytes)
	}

	text, err := json.Marshal(file{Version: fileVersion, Sessions: []Record{record}})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBadRecord, err)
	}

	return readsBack(append(text, '\n'))
}

func readsBack(text []byte) error {
	if int64(len(text)) > maxFileBytes() {
		return fmt.Errorf("%w: it would be more than %d bytes", ErrBadFile, maxFileBytes())
	}

	_, err := parse(text)
	if err != nil {
		return err
	}

	return nil
}

func renameCause(err error) error {
	linkErr, isLink := errors.AsType[*os.LinkError](err)
	if isLink {
		return linkErr.Err
	}

	return err
}

func checkAll(records []Record) error {
	problems := []error{}

	if len(records) > MaxRecords() {
		problems = append(problems, fmt.Errorf("%w: %d records, at most %d", ErrBadFile,
			len(records), MaxRecords()))
	}

	for _, record := range records {
		problems = append(problems, CheckRecord(record))
	}

	return errors.Join(problems...)
}

func writeTemporary(dir string, text []byte) (string, error) {
	temporary, err := os.CreateTemp(dir, temporaryPattern)
	if err != nil {
		return "", fmt.Errorf("making a temporary file: %w", err)
	}

	path := temporary.Name()

	_, err = temporary.Write(text)
	if err == nil {
		err = temporary.Sync()
	}

	closeErr := temporary.Close()

	err = errors.Join(err, closeErr)
	if err != nil {
		_ = os.Remove(path)

		return "", fmt.Errorf("writing a temporary file: %w", err)
	}

	return path, nil
}

// Read is the record in dir: none when there is no file.
func Read(dir string) ([]Record, error) {
	return readAs(dir, os.Getuid())
}

func readAs(dir string, uid int) ([]Record, error) {
	path := filepath.Join(dir, FileName)

	opened, err := openNoFollow(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	defer func() { _ = opened.Close() }()

	text, err := readOwnFile(opened, uid)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	records, err := parse(text)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	return records, nil
}

func openNoFollow(path string) (*os.File, error) {
	descriptor, err := unix.Open(path,
		unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)

	switch {
	case errors.Is(err, unix.ENOENT):
		return nil, fmt.Errorf("reading %s: %w", path, os.ErrNotExist)
	case errors.Is(err, unix.ELOOP):
		return nil, fmt.Errorf("reading %s: %w: it is a link", path, ErrBadFile)
	case err != nil:
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	return os.NewFile(uintptr(descriptor), path), nil
}

func readOwnFile(opened *os.File, uid int) ([]byte, error) {
	info, err := opened.Stat()
	if err != nil {
		return nil, fmt.Errorf("looking at the file: %w", err)
	}

	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: it is not a regular file", ErrBadFile)
	}

	if info.Mode().Perm() != fileMode {
		return nil, fmt.Errorf("%w: its mode is %v, not %v", ErrBadFile, info.Mode().Perm(),
			fileMode)
	}

	stat, read := info.Sys().(*syscall.Stat_t)
	if !read {
		return nil, fmt.Errorf("%w: its owner cannot be read", ErrBadFile)
	}

	if int64(stat.Uid) != int64(uid) {
		return nil, fmt.Errorf("%w: it belongs to another user", ErrBadFile)
	}

	text, err := io.ReadAll(io.LimitReader(opened, maxFileBytes()+1))
	if err != nil {
		return nil, fmt.Errorf("reading the file: %w", err)
	}

	if int64(len(text)) > maxFileBytes() {
		return nil, fmt.Errorf("%w: it is more than %d bytes", ErrBadFile, maxFileBytes())
	}

	return text, nil
}

func parse(text []byte) ([]Record, error) {
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.DisallowUnknownFields()

	var parsed file

	err := decoder.Decode(&parsed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadFile, err)
	}

	var after json.RawMessage

	err = decoder.Decode(&after)
	if !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: there is more after the record", ErrBadFile)
	}

	if parsed.Version != fileVersion {
		return nil, fmt.Errorf("%w: version %d, want %d", ErrBadFile, parsed.Version,
			fileVersion)
	}

	err = checkAll(parsed.Sessions)
	if err != nil {
		return nil, err
	}

	// encoding/json matches keys in any case and lets the last of two win: only Write's bytes pass.
	written, err := json.Marshal(parsed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadFile, err)
	}

	if !bytes.Equal(append(written, '\n'), text) {
		return nil, fmt.Errorf("%w: it is not written as Conn writes it", ErrBadFile)
	}

	return parsed.Sessions, nil
}
