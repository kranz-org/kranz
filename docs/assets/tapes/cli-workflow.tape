# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.20.0
# Regenerate from the repository root: vhs docs/assets/tapes/cli-workflow.tape
Output docs/assets/cli-workflow.gif

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 560
Set Padding 16
Set LineHeight 1.2
Set Framerate 12
Set TypingSpeed 18ms

Set TypingSpeed 1ms
Hide
Type `DEMO_DIR=$(mktemp -d /tmp/kranz-demo.XXXXXX); DEMO_DIR=$(cd $DEMO_DIR && pwd -P); mkdir -p "$DEMO_DIR/user" "$DEMO_DIR/tmp"; export HOME="$DEMO_DIR/user" XDG_CONFIG_HOME="$DEMO_DIR/user" TMPDIR="$DEMO_DIR/tmp"`
Enter
Type `mkdir -p "$DEMO_DIR"`
Enter
Type `cp examples/mcp-shared-runtime/kranz.yaml examples/mcp-shared-runtime/api.py bin/docs-demo/kranz "$DEMO_DIR/"`
Enter
Type `"$DEMO_DIR/kranz" -C "$DEMO_DIR" up --start -d`
Enter
Sleep 3s
Type `"$DEMO_DIR/kranz" -C "$DEMO_DIR" stop worker >/dev/null`
Enter
Sleep 1s
Type `cd "$DEMO_DIR" && unset NO_COLOR && export TERM=xterm-256color COLORTERM=truecolor FORCE_COLOR=1 PATH="$DEMO_DIR:$PATH" && PS1='$ ' && clear`
Enter
Set TypingSpeed 18ms
Show

# One service is stopped, so the filter and the row template both have work to do.
Type "kranz status"
Enter
Sleep 1500ms
Type "kranz status --filter state=running --format 'table {{.Name}}\t{{.State}}\t{{.Health}}\t{{.Uptime}}'"
Enter
Sleep 1800ms

# Preview the blast radius before acting: web depends on api, so it restarts too.
Type "kranz plan api --operation restart"
Enter
Sleep 1800ms
Type "kranz restart api"
Enter
Sleep 2s

# The restart is a second numbered run; logs address it as the newest one.
Type "kranz runs api --limit 2"
Enter
Sleep 2s
Type "kranz logs api --run -1 --tail 3"
Enter
Sleep 3s

Hide
Type `"$DEMO_DIR/kranz" -C "$DEMO_DIR" down >/dev/null 2>&1 || true`
Enter
Type `rm -rf "$DEMO_DIR"`
Enter
Sleep 2s
