package app

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/kranz-org/kranz/internal/testutil"
)

func TestKranzHelperProcess(t *testing.T) { testutil.RunHelper() }

func TestActionProbeProcess(t *testing.T) {
	args := os.Args[1:]
	if len(args) < 2 || args[0] != "-test.run=^TestActionProbeProcess$" || args[1] != "--" {
		return
	}
	if err := os.WriteFile("argv.txt", []byte(strings.Join(args[2:], "\n")+"\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile("env.txt", []byte(os.Getenv("PAYLOAD")), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
