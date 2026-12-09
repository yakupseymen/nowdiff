Output demo/demo.gif

Set Shell "bash"
Set FontSize 15
Set Width 1200
Set Height 700
Set Padding 16
Set Theme "Catppuccin Mocha"
Set TypingSpeed 35ms

Hide
Type "rm -rf /tmp/nowdiff-demo-config"
Enter
Type "export XDG_CONFIG_HOME=/tmp/nowdiff-demo-config"
Enter
Type "go build -o nowdiff ./cmd/nowdiff && bash demo/setup.sh"
Enter
Sleep 2s
Show

Type "clear"
Enter
Sleep 400ms
Type "./nowdiff /tmp/nowdiff-demo"
Enter
Sleep 2s

Type "j"
Sleep 400ms
Type "d"
Sleep 1400ms
Type "c"
Sleep 1400ms
Sleep 3200ms
Type "s"
Sleep 1000ms
Right
Sleep 1300ms
Right
Sleep 1300ms
Escape
Sleep 600ms
Sleep 3200ms
Type "l"
Sleep 1400ms
Type "q"
Sleep 600ms
Sleep 3200ms
Type "q"
Sleep 400ms
