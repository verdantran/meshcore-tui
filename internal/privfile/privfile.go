// Package privfile writes files only their owner can read, into folders no one else can change.
package privfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const maxRead = 16 << 20

// Write replaces path with data, atomically.
func Write(path string, data []byte) error {
	return WriteWith(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// WriteWith writes to a 0600 temp file and renames it over path.
func WriteWith(path string, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if err := Dir(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// OpenRegular opens a user-chosen regular file without blocking on FIFOs or devices.
func OpenRegular(path string) (*os.File, error) {
	f, err := openNonBlock(path)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s isn't a regular file", path)
	}
	return f, nil
}

// Open opens a private regular file (following symlinks into folders you control) and tightens it to 0600.
func Open(path string) (*os.File, error) {
	if err := folder(filepath.Dir(path)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, &os.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
		}
		return nil, err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, &os.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
		}
		return nil, err
	}
	if err := folder(filepath.Dir(real)); err != nil {
		return nil, err
	}
	f, err := openNoFollow(real)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s isn't a regular file", path)
	}
	if err := own(path, f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Read reads a private file and tightens it to 0600 if readable by others.
func Read(path string) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRead+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxRead {
		return nil, fmt.Errorf("%s is larger than %d MB", path, maxRead>>20)
	}
	return data, nil
}

// Dir makes dir if need be, and refuses one that another user owns or others can write to, or that sits
// in a folder someone else could swap it out of.
func Dir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return folder(dir)
}

func folder(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if err := check(dir, fi); err != nil {
		return err
	}
	return parents(dir)
}
