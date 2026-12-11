package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPowerShellCompletionInNativeShell(t *testing.T) {
	for _, name := range []string{"pwsh", "powershell"} {
		t.Run(name, func(t *testing.T) {
			powershell := lookShell(t, name)
			script := writeScript(t, "powershell", "kranz.ps1")
			dir := t.TempDir()
			exeName := "kranz"
			if runtime.GOOS == "windows" {
				exeName += ".exe"
			}
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(executable)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, exeName), data, 0o700); err != nil {
				t.Fatal(err)
			}
			driver := filepath.Join(dir, "probe.ps1")
			const probe = `$ErrorActionPreference = 'Stop'
. $env:KRANZ_TEST_COMPLETION_SCRIPT
function Check-Completion($suffix, $expected, $unexpected) {
    $line = $env:KRANZ_TEST_COMPLETION_COMMAND + ' ' + $suffix
    $items = (TabExpansion2 -inputScript $line -cursorColumn $line.Length).CompletionMatches.CompletionText
    foreach ($word in $expected) {
        if ($items -notcontains $word) { throw "$line missed $word in [$items]" }
    }
    foreach ($word in $unexpected) {
        if ($items -contains $word) { throw "$line offered $word in [$items]" }
    }
}
Check-Completion 'co' @('completion', 'config') @('--config')
Check-Completion 'config ' @('check', 'show') @()
Check-Completion 'logs --ta' @('--tail') @()
Check-Completion 'logs clear --f' @('--force') @('--follow')
# Windows PowerShell 5.1 consumes a bare -- before invoking the completer.
if ($PSVersionTable.PSVersion.Major -ge 7) {
    Check-Completion 'logs clear --' @('--force') @('--tail', '--follow')
}
Check-Completion 'logs --source st' @('stdout', 'stderr') @('kranz')
Check-Completion '--output json logs --ta' @('--tail') @()
`
			if err := os.WriteFile(driver, []byte(probe), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(powershell, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", driver)
			cmd.Env = append(os.Environ(),
				"PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"KRANZ_TEST_COMPLETION_SCRIPT="+script,
				"KRANZ_TEST_COMPLETION_COMMAND="+exeName,
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("PowerShell completion: %v\n%s", err, out)
			}
		})
	}
}
