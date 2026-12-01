# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.20.0
# Regenerate from the repository root: vhs docs/assets/tapes/config-composition.tape
Output docs/assets/config-composition.gif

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
Type "cd $demo_root/examples/composition/workspace; export HOME=../../../user XDG_CONFIG_HOME=../../../user; trap 'kranz down >/dev/null 2>&1; cd /; rm -rf $demo_root' EXIT; kranz up -d >/dev/null; clear"
Enter
Set TypingSpeed 20ms
Show

Type "kranz"
Enter
Sleep 2500ms

# Open the source-to-service composition map from the dashboard.
Type "m"
Sleep 3500ms

# Switch to the inverse service-to-source view, then return to the include tree.
Tab
Sleep 3500ms
Down 3
Sleep 1500ms
Tab
Sleep 3000ms

Hide
Escape
Type "q"
Sleep 2s

Type "exit"
Enter
