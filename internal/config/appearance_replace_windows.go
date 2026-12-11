package config

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func installProjectFile(temporaryPath, path string) error {
	from, err := windows.UTF16PtrFromString(temporaryPath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	// The temporary file has already been flushed. Write-through makes the
	// replacement durable using Windows' rename API.
	if err := windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return fmt.Errorf("replace project configuration %s: %w", path, err)
	}
	return nil
}
