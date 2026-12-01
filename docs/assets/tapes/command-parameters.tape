# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.20.0
# Regenerate from the repository root: vhs docs/assets/tapes/command-parameters.tape
Output docs/assets/command-parameters.gif

Set Shell "bash"
Set Framerate 12
Set FontSize 15
Set Width 1000
Set Height 620
Set Padding 16
Set LineHeight 1.2
Set TypingSpeed 18ms

Set TypingSpeed 1ms
Hide
Type "DEMO_ROOT=$(mktemp -d /tmp/kranz-demo.XXXXXX); DEMO_ROOT=$(cd $DEMO_ROOT && pwd -P)"
Enter
Type `mkdir -p "$DEMO_ROOT/project" "$DEMO_ROOT/tmp" "$DEMO_ROOT/user"`
Enter
Type `cp examples/action-parameters/kranz.yaml examples/action-parameters/seed.sh "$DEMO_ROOT/project/" && chmod +x "$DEMO_ROOT/project/seed.sh"`
Enter
Type `export HOME="$DEMO_ROOT/user" XDG_CONFIG_HOME="$DEMO_ROOT/user" TMPDIR="$DEMO_ROOT/tmp" PATH="$PWD/bin/docs-demo:$PATH" TERM=xterm-256color COLORTERM=truecolor FORCE_COLOR=1 && unset NO_COLOR`
Enter
Type `kranz -C "$DEMO_ROOT/project" up -d >/dev/null`
Enter
Type `cd "$DEMO_ROOT/project" && PS1='demo$ ' && clear`
Enter
Sleep 1s
Set TypingSpeed 18ms
Show

Type "kranz actions info infra/seed"
Enter
Sleep 2500ms
Type "kranz actions run infra/seed --param env=staging --param count=250 --param label=release-check"
Enter
Sleep 2500ms

Hide
Type `kranz -C "$DEMO_ROOT/project" down >/dev/null 2>&1 || true`
Enter
Type `rm -rf "$DEMO_ROOT"`
Enter
Sleep 1s
