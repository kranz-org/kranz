package shell

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestFindDefaultShell(t *testing.T) {
	tests := []struct {
		name, available, comspec, want string
	}{
		{"PowerShell", "pwsh.exe", "other.exe", "pwsh.exe"},
		{"Windows PowerShell", "powershell.exe", "other.exe", "powershell.exe"},
		{"COMSPEC", "", `C:\Windows\System32\cmd.exe`, `C:\Windows\System32\cmd.exe`},
		{"cmd", "", "", "cmd.exe"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			lookPath := func(name string) (string, error) {
				if name == test.available {
					return name, nil
				}
				return "", errors.New("executable unavailable")
			}
			getenv := func(string) string { return test.comspec }
			if got := findDefaultShell(lookPath, getenv); got != test.want {
				t.Fatalf("findDefaultShell() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCommandCmdScript(t *testing.T) {
	executable, err := exec.LookPath("cmd.exe")
	if err != nil {
		t.Fatal(err)
	}
	output, err := Command(executable, `@echo first& @echo "two words"`).CombinedOutput()
	if err != nil {
		t.Fatalf("cmd script failed: %v\n%s", err, output)
	}
	if got := strings.TrimSpace(strings.ReplaceAll(string(output), "\r\n", "\n")); got != "first\n\"two words\"" {
		t.Fatalf("cmd script output = %q", got)
	}
}
