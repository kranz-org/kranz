//go:build !windows

package config

import (
	"fmt"
	"os"
	"path/filepath"
)

func installProjectFile(temporaryPath, path string) error {
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("replace project configuration %s: %w", path, err)
	}
	// Sync the containing directory so the rename itself survives a sudden
	// power loss, not just the contents of the temporary file.
	directoryHandle, err := os.Open(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("open project configuration directory: %w", err)
	}
	defer directoryHandle.Close() //nolint:errcheck // read-only handle; the Sync error below is the meaningful one.
	if err := directoryHandle.Sync(); err != nil {
		return fmt.Errorf("sync project configuration directory: %w", err)
	}
	return nil
}
