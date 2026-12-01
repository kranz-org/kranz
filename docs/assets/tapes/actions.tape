# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.20.0
# Regenerate from the repository root: vhs docs/assets/tapes/actions.tape
Output docs/assets/actions.gif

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
Type `printf '\nui:\n  theme: dracula\n  background: theme\n' >> "$demo_root/examples/moonflight/kranz.yaml"`
Enter
Type `sed -i.bak '/^[[:space:]]*dir: \.$/d' "$demo_root/examples/moonflight/kranz.yaml"`
Enter
Type "kranz -C $demo_root/examples/moonflight up -d >/dev/null; cd $demo_root/examples/moonflight; trap 'kranz down >/dev/null 2>&1; cd /; rm -rf $demo_root' EXIT; clear"
Enter
Set TypingSpeed 20ms
Show

Type "kranz"
Enter
Sleep 1200ms

# Expand catalog-api and focus its reindex action.
Down
Down
Enter
Down
Sleep 500ms

# Run the same action twice. Kranz keeps two distinct numbered results.
Type "s"
Sleep 1500ms
Type "s"
Sleep 1500ms

# Move back to run #1, forward to run #2, then inspect the retained history.
Type "["
Sleep 2s
Type "]"
Sleep 2s
Type "v"
Sleep 2500ms
Up
Sleep 1s
Down
Sleep 1s

Hide
Escape
Type "q"
Sleep 2s

Type "exit"
Enter
