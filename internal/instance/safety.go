package instance

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

const (
	writableByOthers = 0o022
	maxLinks         = 1
)

// ErrUnsafe is a data folder or lock file that is not safe to keep the secret in.
var ErrUnsafe = errors.New("the data folder is not safe for conn's secret")

type owner struct {
	folder  bool
	regular bool
	uid     int
	mode    fs.FileMode
	links   uint64
}

// widen is n as a uint64: the link count's type differs by system.
func widen[Count uint16 | uint32 | uint64](n Count) uint64 {
	return uint64(n)
}

func ownerOf(info fs.FileInfo) (owner, error) {
	stat, isStat := info.Sys().(*syscall.Stat_t)
	if !isStat {
		return owner{}, fmt.Errorf("%w: the owner of %s cannot be read", ErrUnsafe, info.Name())
	}

	return owner{
		folder:  info.IsDir(),
		regular: info.Mode().IsRegular(),
		uid:     int(stat.Uid),
		mode:    info.Mode().Perm(),
		links:   widen(stat.Nlink),
	}, nil
}

func folderProblem(folder string, facts owner, uid int) error {
	if !facts.folder {
		return fmt.Errorf("%w: %s is not a folder", ErrUnsafe, folder)
	}

	if facts.uid != uid {
		return fmt.Errorf(
			"%w: %s belongs to another user: use a data folder of your own (CONN_DATA)",
			ErrUnsafe, folder)
	}

	if facts.mode&writableByOthers != 0 {
		return fmt.Errorf("%w: other users can write to %s: run chmod go-w %s",
			ErrUnsafe, folder, folder)
	}

	return nil
}

func fileProblem(path string, facts owner, uid int) error {
	if !facts.regular {
		return fmt.Errorf("%w: %s is not a plain file: remove it", ErrUnsafe, path)
	}

	if facts.uid != uid {
		return fmt.Errorf("%w: %s belongs to another user: remove it", ErrUnsafe, path)
	}

	if facts.links > maxLinks {
		return fmt.Errorf("%w: %s has another name (a hard link): remove both", ErrUnsafe, path)
	}

	return nil
}

func openLockFile(folder string, uid, flags int) (*os.File, error) {
	folderInfo, err := os.Stat(folder)
	if err != nil {
		return nil, fmt.Errorf("reading the data folder: %w", err)
	}

	folderFacts, err := ownerOf(folderInfo)
	if err != nil {
		return nil, err
	}

	err = folderProblem(folder, folderFacts, uid)
	if err != nil {
		return nil, err
	}

	path := filepath.Join(folder, FileName)

	file, err := os.OpenFile(path, flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, fileMode)
	if errors.Is(err, syscall.ELOOP) {
		return nil, fmt.Errorf("%w: %s is a symbolic link: remove it", ErrUnsafe, path)
	}

	if err != nil {
		return nil, fmt.Errorf("opening the lock file: %w", err)
	}

	err = checkOpened(file, path, uid)
	if err != nil {
		_ = file.Close()

		return nil, err
	}

	return file, nil
}

func checkOpened(file *os.File, path string, uid int) error {
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("reading the lock file: %w", err)
	}

	facts, err := ownerOf(info)
	if err != nil {
		return err
	}

	err = fileProblem(path, facts, uid)
	if err != nil {
		return err
	}

	err = file.Chmod(fileMode)
	if err != nil {
		return fmt.Errorf("making the lock file private: %w", err)
	}

	return nil
}
