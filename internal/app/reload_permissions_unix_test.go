//go:build unix

package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A scan failure must keep its cause so errors.Is can see a permission error,
// while the message shown for it must not publish the absolute watch path.
func TestReadConfigStampsPreservesPermissionCauseAndRedactsPath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	scope := filepath.Join(t.TempDir(), "scope")
	if err := os.Mkdir(scope, 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, filepath.Join(scope, "kranz.yaml"), "project: Root\nservices: {api: {command: \"true\"}}\n")
	if err := os.Chmod(scope, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(scope, 0o755) })

	_, err := readConfigStamps([]string{scope})
	if err == nil {
		t.Fatal("scan of an unreadable scope succeeded")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("scan error lost its permission cause: %v", err)
	}
	if strings.Contains(err.Error(), scope) {
		t.Fatalf("scan error leaked the absolute watch path: %v", err)
	}
}
