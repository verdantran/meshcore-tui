//go:build !unix && !windows

package radiolock

import (
	"errors"
	"os"
)

func openLock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

func lock(*os.File) error { return errors.ErrUnsupported }
