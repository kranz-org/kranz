# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.20.0
# Regenerate from the repository root: vhs docs/assets/tapes/lifecycle.tape
Output docs/assets/lifecycle.gif

Set Shell "bash"
Set Framerate 12
Set FontSize 15
Set Width 1000
Set Height 620
Set Padding 16
Set LineHeight 1.2

Set TypingSpeed 1ms
Hide
Type "set +o history; unset PROMPT_COMMAND; PS1='demo$ '"
Enter
Type "demo_root=$(mktemp -d /tmp/kranz-demo.XXXXXX); demo_root=$(cd $demo_root && pwd -P); demo_bin=$PWD/bin/docs-demo; mkdir -p $demo_root/user $demo_root/tmp; git ls-files -z examples | xargs -0 tar -cf - | tar -xf - -C $demo_root; export HOME=$demo_root/user XDG_CONFIG_HOME=$demo_root/user TMPDIR=$demo_root/tmp PATH=$demo_bin:/usr/bin:/bin TERM=xterm-256color COLORTERM=truecolor; unset NO_COLOR"
Enter
Type `printf '\nui:\n  theme: tokyo-night\n  background: theme\n' >> "$demo_root/examples/lifecycle/kranz.yaml"`
Enter
Type `sed -i.bak '/^[[:space:]]*dir: \.$/d' "$demo_root/examples/lifecycle/kranz.yaml"`
Enter
Type "cd $demo_root/examples/lifecycle; export HOME=../../user XDG_CONFIG_HOME=../../user; trap 'kranz down >/dev/null 2>&1; cd /; rm -rf $demo_root' EXIT; kranz up -d >/dev/null; clear"
Enter
Set TypingSpeed 20ms
Show

Type "kranz"
Enter
Sleep 3s

# Focus remote-stack, the fully managed detached resource, and start it.
Down
Down
Down
Sleep 1s
Type "s"
Sleep 5s

# Details: the resource exists, but readiness has not passed yet. Lifecycle
# status and health answer different questions.
Type "2"
Sleep 6s

# Back to the list, expand the service, and run the action that makes its
# readiness probe pass.
Type "1"
Sleep 1s
Enter
Sleep 1500ms
Down
Sleep 1s
Type "s"
Sleep 4s

# Move back onto the service itself and scroll to the health rows: readiness
# is passing now, so the dependent service is free to start.
Up
Sleep 1s
Type "2"
Sleep 2s
Down 6
Sleep 6s

# Stopping a detached resource always asks first.
Type "1"
Sleep 1500ms
Type "s"
Sleep 3s
Type "y"
Sleep 4s

Hide
Type "q"
Sleep 1s
Type "y"
Sleep 2s

Type "exit"
Enter
