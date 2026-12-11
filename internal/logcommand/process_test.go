package logcommand

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/testutil"
)

func completed(t *testing.T, command, input string) Snapshot {
	t.Helper()
	p := Start(testOptions(command))
	t.Cleanup(p.Cancel)
	if !p.Send(input, true) {
		t.Fatal("input rejected")
	}
	select {
	case <-p.Done:
	case <-time.After(3 * time.Second):
		t.Fatal("processor did not complete")
	}
	return p.Snapshot()
}

func TestLiveInputIsIncrementalAndPreservesBlankLines(t *testing.T) {
	p := Start(testOptions(testutil.ScriptForShell(testLogShell(), testutil.Argv(t, "cat"))))
	defer p.Cancel()
	for index, input := range []string{"first\n\n", "last\n"} {
		if !p.Send(input, index == 1) {
			t.Fatal("input rejected")
		}
		deadline := time.After(2 * time.Second)
		for len(p.Snapshot().Lines) < index+2 {
			select {
			case <-p.Changed:
			case <-deadline:
				t.Fatal("live output was buffered")
			}
		}
	}
	select {
	case <-p.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("EOF did not finish the command")
	}
	if got := p.Snapshot(); got.Err != nil || strings.Join(got.Lines, "|") != "first||last" {
		t.Fatalf("unexpected live output: %#v", got)
	}
}

func TestFailedCommandsKeepBoundedDiagnostics(t *testing.T) {
	got := completeFixture(t, "flood-stderr", "partial\n")
	if got.Err == nil || !strings.Contains(got.Err.Error(), "exit status 7") || len(got.Err.Error()) > 8300 || len(got.Lines) != 1 {
		t.Fatal("failed command did not retain bounded diagnostics and output")
	}
}

func TestProcessorBoundsRetainedAndUnfinishedOutput(t *testing.T) {
	t.Run("retention", func(t *testing.T) {
		got := completeFixture(t, "repeat", strings.Repeat("0", 300)+"\n", "22000")
		if got.Err != nil || got.First == 0 || len(got.Lines) > MaxOutputLines {
			t.Fatal("output retention was not bounded")
		}
		bytes := 0
		for _, line := range got.Lines {
			bytes += len(line) + 1
		}
		if bytes > MaxOutputBytes {
			t.Fatal("output byte budget exceeded")
		}
	})
	t.Run("unfinished line", func(t *testing.T) {
		got := completeFixture(t, "repeat", "x", "1100000")
		if got.Err == nil || !strings.Contains(got.Err.Error(), "1 MiB") {
			t.Fatal("unbounded partial line was accepted")
		}
	})
}

func completeFixture(t *testing.T, operation string, args ...string) Snapshot {
	t.Helper()
	return completed(t, testutil.ScriptForShell(testLogShell(), testutil.Argv(t, operation, args...)), "")
}

func testOptions(command string) Options {
	return Options{Command: command, Shell: testLogShell(), Environment: os.Environ()}
}

func testLogShell() string {
	if runtime.GOOS == "windows" {
		return "cmd.exe"
	}
	return ""
}

func TestKranzHelperProcess(t *testing.T) { testutil.RunHelper() }
