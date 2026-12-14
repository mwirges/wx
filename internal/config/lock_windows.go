//go:build windows

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/windows"
)

var inProcMu sync.Mutex

func withFileLock(path string, fn func() error) error {
	inProcMu.Lock()
	defer inProcMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("config: mkdir: %w", err)
	}
	lockFile, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("config: open lock: %w", err)
	}
	defer lockFile.Close()

	ol := new(windows.Overlapped)
	h := windows.Handle(lockFile.Fd())
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, ol); err != nil {
		return fmt.Errorf("config: lockfile: %w", err)
	}
	defer func() { _ = windows.UnlockFileEx(h, 0, 1, 0, ol) }()

	return fn()
}
