# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.23.0
# Regenerate from the repository root: vhs docs/assets/tapes/resource-monitor.tape
Output docs/assets/resource-monitor.gif

Set Shell "bash"
Set FontSize 15
Set Width 1000
Set Height 740
Set Padding 16
Set LineHeight 1.2
Set Framerate 12
Set TypingSpeed 4ms

Hide
Type "set +o history; unset PROMPT_COMMAND; PS1='demo$ '"
Enter
Type "demo_root=$(mktemp -d /tmp/kranz-demo.XXXXXX); demo_root=$(cd $demo_root && pwd -P) && trap 'demo down >/dev/null 2>&1; find $demo_root -depth -delete' EXIT"
Enter
Type "mkdir -p $demo_root/work $demo_root/user $demo_root/tmp"
Enter
Type "cp examples/resource-monitor/{kranz.yaml,workload.py} $demo_root/work/"
Enter
Type "demo() { env -i PATH=/usr/bin:/bin TERM=xterm-256color COLORTERM=truecolor HOME=$demo_root/user XDG_CONFIG_HOME=$demo_root/user TMPDIR=$demo_root/tmp ./bin/docs-demo/kranz -C $demo_root/work $@; }; demo up -d cpu-tree memory >/dev/null"
Enter
Sleep 10s
Type "clear; demo attach"
Enter
Sleep 2s
Ctrl+P
Sleep 1s
Show

# The live table shows CPU, RSS, process counts, and service states.
Sleep 3s
# Switch to Environments (2) to inspect host capacity and color-coded System vs This project load.
Type "2"
Sleep 3500ms
Type "1"
Sleep 1500ms
Up
Right 3
Type "d"
Sleep 1200ms
Down
Enter
Sleep 5s
Type "w"
Sleep 2500ms
Escape
Sleep 1500ms
Type "l"
Sleep 2s

Hide
Escape
Type "q"
Enter
Sleep 2s
Type "exit"
Enter
