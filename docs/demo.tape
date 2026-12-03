# Records docs/demo.gif from `azlogtail --demo`.
#
#   go build -o azlogtail ./cmd/azlogtail && PATH="$PWD:$PATH" vhs docs/demo.tape
#
# The demo needs no Azure account, so anyone can record it again.
# AZLOGTAIL_KEYCAST=1 shows the pressed keys on the bottom line.

Output docs/demo.gif

Require azlogtail

Set Shell bash
Set FontSize 22
Set Width 1600
Set Height 900
Set Padding 24
Set Margin 40
Set MarginFill "docs/demo-background.png"
Set WindowBar Colorful
Set BorderRadius 12
Set LineHeight 1.15
Set Theme "Catppuccin Mocha"
Set TypingSpeed 60ms

Hide
Type "export AZLOGTAIL_KEYCAST=1 && clear"
Enter
Show

Type "azlogtail --demo"
Sleep 400ms
Enter
Sleep 1.5s

# Production subscription, then Container Apps: live logs of order-api.
Enter
Sleep 800ms
Enter
Sleep 1.2s
Type "order"
Sleep 500ms
Enter
Sleep 4s

# Back to the resource types, then Container Apps Jobs.
Escape
Sleep 300ms
Escape
Sleep 600ms
Down
Sleep 300ms
Enter
Sleep 1.5s

# A job with no running execution opens its execution history.
Type "reconcile"
Sleep 500ms
Enter
Sleep 2s

# Narrow the history to failed runs and preview the newest one.
Type "Failed"
Sleep 2.5s

# Move into the log pane and open the failed query's SQL.
Enter
Sleep 800ms
Up
Sleep 600ms
Enter
Sleep 1.5s
Type "s"
Sleep 3s
Escape
Sleep 1s
