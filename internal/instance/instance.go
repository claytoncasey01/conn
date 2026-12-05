// Package instance keeps one Conn per data folder through a lock on a private file.
package instance

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/claytoncasey01/conn/internal/secret"
)

const (
	// FileName is the lock file in the data folder.
	FileName = "conn.lock"

	folderMode = 0o700
	fileMode   = 0o600

	maxFileBytes = 4 << 10

	acquireAttempts = 20
	acquireWait     = 10 * time.Millisecond
)

// ErrHeld is a data folder another Conn holds.
var ErrHeld = errors.New("another conn is running on this data folder")

// Holder is what the Conn holding a folder wrote: its process id, address and secret.
type Holder struct {
	PID    int
	URL    string
	Secret secret.Secret
}

type holderFile struct {
	PID    int    `json:"pid"`
	URL    string `json:"url"`
	Secret string `json:"secret,omitempty"`
}

// Lock is a data folder this process holds.
type Lock struct {
	file *os.File
}

// Acquire takes the folder's lock, creating the folder and the lock file when missing.
func Acquire(folder string) (*Lock, error) {
	return acquire(folder, os.Getuid())
}

func acquire(folder string, uid int) (*Lock, error) {
	err := os.MkdirAll(folder, folderMode)
	if err != nil {
		return nil, fmt.Errorf("making the data folder: %w", err)
	}

	file, err := openLockFile(folder, uid, os.O_RDWR|os.O_CREATE)
	if err != nil {
		return nil, err
	}

	err = lockWithRetry(file)
	if err != nil {
		_ = file.Close()

		return nil, err
	}

	return &Lock{file: file}, nil
}

func lockWithRetry(file *os.File) error {
	var err error

	for attempt := range acquireAttempts {
		err = lock(file)
		if !errors.Is(err, ErrHeld) {
			return err
		}

		if attempt < acquireAttempts-1 {
			time.Sleep(acquireWait)
		}
	}

	return err
}

func lock(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrHeld
	}

	if err != nil {
		return fmt.Errorf("locking the data folder: %w", err)
	}

	return nil
}

// Publish writes the holder's details into the lock file in place, as a copy would lose the lock.
func (l *Lock) Publish(holder Holder) error {
	data, err := json.Marshal(holderFile{
		PID: holder.PID, URL: holder.URL, Secret: holder.Secret.String(),
	})
	if err != nil {
		return fmt.Errorf("writing the lock file: %w", err)
	}

	err = l.file.Truncate(0)
	if err != nil {
		return fmt.Errorf("writing the lock file: %w", err)
	}

	_, err = l.file.WriteAt(append(data, '\n'), 0)
	if err != nil {
		return fmt.Errorf("writing the lock file: %w", err)
	}

	err = l.file.Sync()
	if err != nil {
		return fmt.Errorf("writing the lock file: %w", err)
	}

	return nil
}

// Release empties the lock file and lets the folder go.
func (l *Lock) Release() error {
	truncateErr := l.file.Truncate(0)
	closeErr := l.file.Close()

	return errors.Join(truncateErr, closeErr)
}

// Running is the Conn holding the folder, and false when none does.
func Running(folder string) (Holder, bool, error) {
	return running(folder, os.Getuid())
}

func running(folder string, uid int) (Holder, bool, error) {
	file, err := openLockFile(folder, uid, os.O_RDWR)
	if errors.Is(err, os.ErrNotExist) {
		return Holder{}, false, nil
	}

	if err != nil {
		return Holder{}, false, err
	}

	defer func() { _ = file.Close() }()

	err = lock(file)
	if err == nil {
		return Holder{}, false, nil
	}

	if !errors.Is(err, ErrHeld) {
		return Holder{}, false, err
	}

	return read(file), true, nil
}

func read(file *os.File) Holder {
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes))
	if err != nil {
		return Holder{}
	}

	var written holderFile

	err = json.Unmarshal(data, &written)
	if err != nil {
		return Holder{}
	}

	holder := Holder{PID: written.PID, URL: written.URL, Secret: secret.Secret{}}
	if written.Secret == "" {
		return holder
	}

	holder.Secret, err = secret.Parse(written.Secret)
	if err != nil {
		return Holder{}
	}

	return holder
}
