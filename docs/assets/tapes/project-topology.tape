# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.23.0
# Regenerate from the repository root: vhs docs/assets/tapes/project-topology.tape
Output docs/assets/project-topology.gif

Set Shell "bash"
Set FontSize 15
Set Width 1120
Set Height 760
Set Padding 16
Set LineHeight 1.2
Set Framerate 15
Set TypingSpeed 5ms

Hide
Type "set +o history; unset PROMPT_COMMAND; PS1='demo$ '"
Enter
Type "demo_root=$(mktemp -d /tmp/kranz-demo.XXXXXX); demo_root=$(cd $demo_root && pwd -P) && trap 'find $demo_root -depth -delete' EXIT"
Enter
Type "mkdir -p $demo_root/work $demo_root/user $demo_root/tmp"
Enter
Type "cp examples/environments/hybrid-ssh-wsl.yaml $demo_root/work/kranz.yaml"
Enter
Type "clear; env -i PATH=/usr/bin:/bin TERM=xterm-256color COLORTERM=truecolor HOME=$demo_root/user XDG_CONFIG_HOME=$demo_root/user TMPDIR=$demo_root/tmp ./bin/docs-demo/kranz -C $demo_root/work"
Enter
Sleep 2s
Show

# The dashboard lists local services, Compose stacks, SSH commands, and tunnels together.
Sleep 2s
Down
Sleep 800ms
Enter
Sleep 1500ms
Down 3
Sleep 1200ms

# Press g to inspect the full project topology across every environment.
Type "g"
Sleep 3s
Down 8
Sleep 2500ms
Up 8
Sleep 2s

# Return to the dashboard.
Escape
Sleep 1500ms

Hide
Type "q"
Sleep 500ms
Type "y"
Sleep 1s
Type "exit"
Enter
