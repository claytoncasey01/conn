package reviews

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

const operationOpen = "open"

type folderFacts struct {
	link   bool
	folder bool
	owner  uint32
}

func checkFolderFacts(folder string, facts folderFacts, uid int) error {
	if facts.link {
		return fmt.Errorf("%w: %s is a link", ErrNotOwnFolder, folder)
	}

	if !facts.folder {
		return fmt.Errorf("%w: %s is not a folder", ErrNotOwnFolder, folder)
	}

	if int64(facts.owner) != int64(uid) {
		return fmt.Errorf("%w: %s belongs to another user", ErrNotOwnFolder, folder)
	}

	return nil
}

// CheckOwnFolder refuses folder unless it is a real folder the person owns.
func CheckOwnFolder(folder string) error {
	info, err := os.Lstat(folder)
	if err != nil {
		return asIs(err)
	}

	owner, read := info.Sys().(*syscall.Stat_t)
	if !read {
		return fmt.Errorf("%w: the owner of %s cannot be read", ErrNotOwnFolder, folder)
	}

	facts := folderFacts{
		link: info.Mode()&fs.ModeSymlink != 0, folder: info.IsDir(), owner: owner.Uid,
	}

	return checkFolderFacts(folder, facts, os.Getuid())
}

func openOwnFolder(folder string) (int, error) {
	descriptor, err := unix.Open(folder,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)

	switch {
	case errors.Is(err, unix.ELOOP):
		return -1, fmt.Errorf("%w: %s is a link", ErrNotOwnFolder, folder)
	case errors.Is(err, unix.ENOTDIR):
		return -1, fmt.Errorf("%w: %s is not a folder", ErrNotOwnFolder, folder)
	case err != nil:
		return -1, asIs(&fs.PathError{Op: operationOpen, Path: folder, Err: err})
	}

	var stat unix.Stat_t

	err = unix.Fstat(descriptor, &stat)
	if err != nil {
		_ = unix.Close(descriptor)

		return -1, asIs(&fs.PathError{Op: "stat", Path: folder, Err: err})
	}

	facts := folderFacts{
		link: false, folder: stat.Mode&unix.S_IFMT == unix.S_IFDIR, owner: stat.Uid,
	}

	err = checkFolderFacts(folder, facts, os.Getuid())
	if err != nil {
		_ = unix.Close(descriptor)

		return -1, err
	}

	return descriptor, nil
}

// OpenInOwnFolder opens name in folder for reading, following no link.
func OpenInOwnFolder(folder, name string) (*os.File, error) {
	err := CheckOwnFolder(folder)
	if err != nil {
		return nil, err
	}

	return openInFolder(folder, name)
}

func openInFolder(folder, name string) (*os.File, error) {
	descriptor, err := openOwnFolder(folder)
	if err != nil {
		return nil, err
	}

	defer func() { _ = unix.Close(descriptor) }()

	path := filepath.Join(folder, name)

	opened, err := unix.Openat(descriptor, name,
		unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, asIs(&fs.PathError{Op: operationOpen, Path: path, Err: err})
	}

	return os.NewFile(uintptr(opened), path), nil
}

// UnlinkInOwnFolder removes name from folder, only when folder is the person's own.
func UnlinkInOwnFolder(folder, name string) error {
	descriptor, err := openOwnFolder(folder)
	if err != nil {
		return err
	}

	defer func() { _ = unix.Close(descriptor) }()

	return removeUnlessFolder(descriptor, filepath.Join(folder, name), name)
}

func writeNewPrivate(path, content string) error {
	folder, name := filepath.Dir(path), filepath.Base(path)

	descriptor, err := openOwnFolder(folder)
	if err != nil {
		return err
	}

	defer func() { _ = unix.Close(descriptor) }()

	err = removeUnlessFolder(descriptor, path, name)
	if err != nil {
		return err
	}

	opened, err := unix.Openat(descriptor, name,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, privateFileMode)
	if err != nil {
		return asIs(&fs.PathError{Op: operationOpen, Path: path, Err: err})
	}

	file := os.NewFile(uintptr(opened), path)

	_, err = file.WriteString(content)
	if err == nil {
		err = file.Chmod(privateFileMode)
	}

	closeErr := file.Close()

	if err != nil {
		return asIs(err)
	}

	return asIs(closeErr)
}

func removeUnlessFolder(descriptor int, path, name string) error {
	var stat unix.Stat_t

	err := unix.Fstatat(descriptor, name, &stat, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}

	if err != nil {
		return asIs(&fs.PathError{Op: "stat", Path: path, Err: err})
	}

	if stat.Mode&unix.S_IFMT == unix.S_IFDIR {
		return nil
	}

	err = unix.Unlinkat(descriptor, name, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}

	if err != nil {
		return asIs(&fs.PathError{Op: "remove", Path: path, Err: err})
	}

	return nil
}
