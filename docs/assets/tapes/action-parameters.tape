# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.20.0
# Regenerate from the repository root: vhs docs/assets/tapes/action-parameters.tape
Output docs/assets/action-parameters.gif

Set Shell "bash"
Set Framerate 12
Set FontSize 15
Set Width 1000
Set Height 620
Set Padding 16
Set LineHeight 1.2
Set TypingSpeed 25ms

Set TypingSpeed 1ms
Hide
Type "DEMO_ROOT=$(mktemp -d /tmp/kranz-demo.XXXXXX); DEMO_ROOT=$(cd $DEMO_ROOT && pwd -P)"
Enter
Type `mkdir -p "$DEMO_ROOT/project" "$DEMO_ROOT/user" "$DEMO_ROOT/tmp"`
Enter
Type `cp examples/action-parameters/kranz.yaml examples/action-parameters/seed.sh "$DEMO_ROOT/project/"`
Enter
Type `printf '\nui:\n  theme: tokyo-night\n  accent: "#7DCFFF"\n  background: theme\n  color_mode: dark\n' >> "$DEMO_ROOT/project/kranz.yaml"`
Enter
Type `chmod +x "$DEMO_ROOT/project/seed.sh" && export HOME="$DEMO_ROOT/user" XDG_CONFIG_HOME="$DEMO_ROOT/user" TMPDIR="$DEMO_ROOT/tmp" PATH="$PWD/bin/docs-demo:$PATH" TERM=xterm-256color COLORTERM=truecolor FORCE_COLOR=1 && unset NO_COLOR`
Enter
Type `kranz -C "$DEMO_ROOT/project" up -d >/dev/null && cd "$DEMO_ROOT/project"; clear`
Enter
Sleep 1s
Set TypingSpeed 18ms
Show

Type "kranz"
Enter
Sleep 1500ms
Down
Enter
Down
Enter
Sleep 1200ms
Down
Down
Enter
Down
Down
Space
Sleep 900ms
Down
Down
Down
Enter
Sleep 1200ms
Up
Up
Up
Up
Up
Up
Up
Type "c"
Sleep 1200ms
Down
Enter
Backspace 3
Type "250"
Enter
Sleep 1200ms
Type "s"
Sleep 1200ms
Enter
Sleep 1800ms

Hide
Type "q"
Sleep 500ms
Type "d"
Sleep 500ms
Type `kranz -C "$DEMO_ROOT/project" down >/dev/null 2>&1 || true`
Enter
Type "cd /tmp"
Enter
Type `rm -rf "$DEMO_ROOT"`
Enter
Sleep 1s
