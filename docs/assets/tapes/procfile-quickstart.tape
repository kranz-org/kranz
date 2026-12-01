# Build first: make build BIN_DIR=bin/docs-demo VERSION=0.20.0
# Regenerate from the repository root: vhs docs/assets/tapes/procfile-quickstart.tape
Output docs/assets/procfile-quickstart.gif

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
Type "cp $demo_root/examples/procfile/.env.example $demo_root/examples/procfile/.env"
Enter
Type "cd $demo_root/examples/procfile; export HOME=../../user XDG_CONFIG_HOME=../../user; trap 'kranz down >/dev/null 2>&1; cd /; rm -rf $demo_root' EXIT; kranz up -d >/dev/null; clear"
Enter
Set TypingSpeed 20ms
Show

# The whole configuration is three lines of Procfile.
Type "cat Procfile"
Enter
Sleep 3s

Type "kranz"
Enter
Sleep 3s

Type "a"
Sleep 1s
Type "s"
Sleep 6s

# Details shows the listener discovered from the running process.
Type "2"
Sleep 5s

Hide
Type "1"
Type "q"
Sleep 1s
Type "y"
Sleep 3s

Type "exit"
Enter
