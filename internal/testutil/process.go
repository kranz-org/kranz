// Package testutil provides native subprocess fixtures for integration tests.
package testutil

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/shell"
)

const helperFlag = "-test.run=^TestKranzHelperProcess$"

// Argv reexecutes the current test binary with a single encoded fixture request.
func Argv(t *testing.T, operation string, args ...string) []string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return helperArgs(executable, operation, args)
}

func helperArgs(executable, operation string, args []string) []string {
	data, _ := json.Marshal(append([]string{operation}, args...))
	return []string{executable, helperFlag, "--", base64.RawURLEncoding.EncodeToString(data)}
}

// Script runs the fixture through the normal platform shell used by Kranz.
func Script(t *testing.T, operation string, args ...string) string {
	return ScriptArgv(Argv(t, operation, args...))
}

// Sequence runs ordered fixture operations through one subprocess.
func Sequence(t *testing.T, steps ...[]string) string {
	t.Helper()
	data, err := json.Marshal(steps)
	if err != nil {
		t.Fatal(err)
	}
	return Script(t, "sequence", string(data))
}

// YAMLScalar quotes a fixture script and protects shell dollars from interpolation.
func YAMLScalar(script string) string {
	return strconv.Quote(strings.ReplaceAll(script, "$", "$$"))
}

func ScriptArgv(argv []string) string { return ScriptForShell("", argv) }

func ScriptForShell(shellName string, argv []string) string {
	_, flags := shell.Args(shellName, "")
	words := make([]string, len(argv))
	switch flags[0] {
	case "-NoProfile":
		for index, arg := range argv {
			words[index] = "'" + strings.ReplaceAll(arg, "'", "''") + "'"
		}
		return "& " + strings.Join(words, " ") + "; exit $LASTEXITCODE"
	case "/C":
		for index, arg := range argv {
			words[index] = `"` + arg + `"`
		}
		return strings.Join(words, " ")
	default:
		for index, arg := range argv {
			words[index] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
		}
		return "exec " + strings.Join(words, " ")
	}
}

// RunHelper is called from the package's TestKranzHelperProcess entry point.
// Only its subprocess exits here, with no testing output or race-exit delay.
func RunHelper() {
	for index, arg := range os.Args[:len(os.Args)-1] {
		if arg != "--" || index == 0 || os.Args[index-1] != helperFlag {
			continue
		}
		var request []string
		data, err := base64.RawURLEncoding.DecodeString(os.Args[index+1])
		if err == nil {
			err = json.Unmarshal(data, &request)
		}
		if err != nil || len(request) == 0 {
			_, _ = fmt.Fprintln(os.Stderr, "invalid subprocess fixture request", err)
			syscall.Exit(2)
		}
		if err := runOperation(request[0], append(request[1:], os.Args[index+2:]...)); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			syscall.Exit(1)
		}
		syscall.Exit(0)
	}
}

func runOperation(operation string, args []string) error {
	switch operation {
	case "sequence":
		var steps [][]string
		if err := json.Unmarshal([]byte(args[0]), &steps); err != nil {
			return err
		}
		for _, step := range steps {
			if err := runOperation(step[0], step[1:]); err != nil {
				return err
			}
		}
	case "listen":
		return listen(args[0])
	case "listen-switch":
		if _, err := os.Stat(args[0]); err == nil {
			return listen(args[2])
		}
		if err := os.WriteFile(args[0], nil, 0o600); err != nil {
			return err
		}
		return listen(args[1])
	case "sleep":
		return pause(args[0])
	case "stdout-sleep":
		_, _ = fmt.Fprint(os.Stdout, args[0])
		return pause(args[1])
	case "flood-stderr":
		_, _ = fmt.Fprint(os.Stdout, args[0])
		_, _ = fmt.Fprint(os.Stderr, strings.Repeat("error", 20_000))
		syscall.Exit(7)
	case "streams":
		_, _ = fmt.Fprint(os.Stdout, args[0])
		_, _ = fmt.Fprint(os.Stderr, args[1])
		if len(args) > 2 {
			return runOperation("exit", args[2:])
		}
	case "env":
		values := make([]string, len(args))
		for index, key := range args {
			values[index] = os.Getenv(key)
		}
		_, err := fmt.Fprintln(os.Stdout, strings.Join(values, ":"))
		return err
	case "repeat":
		count, err := strconv.Atoi(args[1])
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(os.Stdout, strings.Repeat(args[0], count))
		return err
	case "stdout":
		_, _ = fmt.Fprint(os.Stdout, strings.Join(args, " "))
	case "echo":
		_, _ = fmt.Fprintln(os.Stdout, strings.Join(args, " "))
	case "stderr":
		_, _ = fmt.Fprint(os.Stderr, strings.Join(args, " "))
	case "exit":
		var code int
		if _, err := fmt.Sscan(args[0], &code); err != nil {
			return err
		}
		syscall.Exit(code)
	case "env-streams":
		if _, err := fmt.Fprintln(os.Stdout, args[0]+os.Getenv(args[1])); err != nil {
			return err
		}
		fmt.Fprint(os.Stderr, args[2])
	case "environment-line":
		values := []string{args[0]}
		for _, key := range args[1:] {
			value, present := os.LookupEnv(key)
			if !present {
				value = "unset"
			}
			values = append(values, value)
		}
		_, err := fmt.Fprintln(os.Stdout, strings.Join(values, ":"))
		return err
	case "cat-env":
		data, err := os.ReadFile(os.Getenv(args[0]))
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(data)
		return err
	case "cat":
		_, err := io.Copy(os.Stdout, os.Stdin)
		return err
	case "filter":
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			line := scanner.Text()
			switch args[0] {
			case "ansi":
				line = "\x1b[32m" + line + "\x1b[0m"
			case "upper", "detail":
				line = strings.ToUpper(line)
			case "first":
				_, err := fmt.Fprintln(os.Stdout, line)
				return err
			default:
				return fmt.Errorf("unknown line transformation %q", args[0])
			}
			_, _ = fmt.Fprintln(os.Stdout, line)
			if args[0] == "detail" {
				if _, err := fmt.Fprintln(os.Stdout, "detail"); err != nil {
					return err
				}
			}
		}
		return scanner.Err()
	case "exists":
		_, err := os.Stat(args[0])
		return err
	case "fail-once":
		if _, err := os.Stat(args[0]); err == nil {
			return nil
		}
		if err := os.WriteFile(args[0], nil, 0o600); err != nil {
			return err
		}
		syscall.Exit(1)
	case "remove":
		return os.Remove(args[0])
	case "write-cwd":
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		return os.WriteFile(args[0], []byte(cwd), 0o600)
	case "write-env":
		return os.WriteFile(args[0], []byte(os.Getenv(args[1])), 0o600)
	case "write":
		return os.WriteFile(args[0], []byte(args[1]), 0o600)
	case "append-arg":
		if err := pause("200ms"); err != nil {
			return err
		}
		return runOperation("append", []string{args[0], args[1] + "\n"})
	case "append":
		file, err := os.OpenFile(args[0], os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		_, err = file.WriteString(args[1])
		return err
	case "tree":
		childArgs := helperArgs(os.Args[0], "sleep", []string{"60s"})
		child := exec.Command(childArgs[0], childArgs[1:]...)
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(os.Stdout, child.Process.Pid); err != nil {
			_ = child.Process.Kill()
			_ = child.Wait()
			return err
		}
		return child.Wait()
	default:
		return fmt.Errorf("unknown subprocess fixture operation %q", operation)
	}
	return nil
}

func pause(value string) error {
	duration, err := time.ParseDuration(value)
	if err != nil {
		return err
	}
	time.Sleep(duration)
	return nil
}

func listen(port string) error {
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		_ = conn.Close()
	}
}
