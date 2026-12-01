# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.20.0
# Regenerate from the repository root: vhs docs/assets/tapes/shutdown-progress.tape
Output docs/assets/shutdown-progress.gif

Set Shell "bash"
Set FontSize 15
Set Width 1000
Set Height 620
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
Type "cp examples/shutdown-progress/kranz.yaml $demo_root/work/"
Enter
Type "demo() { env -i PATH=/usr/bin:/bin TERM=xterm-256color COLORTERM=truecolor HOME=$demo_root/user XDG_CONFIG_HOME=$demo_root/user TMPDIR=$demo_root/tmp ./bin/docs-demo/kranz -C $demo_root/work $@; }; demo up -d api >/dev/null"
Enter
Sleep 2s
Type "clear; demo attach"
Enter
Sleep 2s
Type "q"
Sleep 500ms
Show

# Confirm, hide the dialog, then cancel while the API is still stopping.
Sleep 2s
Enter
Sleep 1600ms
Escape
Sleep 1s
Type "a"
Sleep 3s

# Restart the API and leave the second shutdown running in the background.
Type "s"
Sleep 2s
Type "q"
Sleep 1s
Enter
Sleep 4900ms
Type "q"
Sleep 800ms
Hide
Set TypingSpeed 1ms
Type "clear; if demo status >/dev/null 2>&1; then echo 'The supervisor is still stopping services.'; fi"
Enter
Sleep 200ms
Show
Sleep 4500ms
Hide
Type "clear; if ! demo status >/dev/null 2>&1; then echo 'Shutdown complete.'; fi"
Enter
Sleep 200ms
Show
Sleep 2s
Hide
Type "exit"
Enter
