package shell

import (
	"slices"
	"testing"
)

func TestArgs(t *testing.T) {
	const script = `echo "hello world"`
	tests := []struct {
		executable string
		flags      []string
	}{
		{"cmd.exe", []string{"/C"}},
		{`C:\Windows\System32\cmd.exe`, []string{"/C"}},
		{"powershell.exe", []string{"-NoProfile", "-Command"}},
		{"pwsh", []string{"-NoProfile", "-Command"}},
		{`C:\Program Files\Git\bin\bash.exe`, []string{"-c"}},
		{"/bin/sh", []string{"-c"}},
		{"zsh", []string{"-c"}},
		{"CMD.EXE", []string{"/C"}},
		{"custom-shell", []string{"-c"}},
	}
	for _, test := range tests {
		t.Run(test.executable, func(t *testing.T) {
			executable, args := Args(test.executable, script)
			if want := append(test.flags, script); executable != test.executable || !slices.Equal(args, want) {
				t.Fatalf("Args() = %q, %q, want %q, %q", executable, args, test.executable, want)
			}
		})
	}
}

func TestArgsDefault(t *testing.T) {
	executable, args := Args("", "echo hello")
	wantExecutable, wantArgs := Args(Default(), "echo hello")
	if executable != wantExecutable || !slices.Equal(args, wantArgs) {
		t.Fatalf("Args() = %q, %q, want %q, %q", executable, args, wantExecutable, wantArgs)
	}
}
