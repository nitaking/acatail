package azlogtail

import (
	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/x/ansi"
)

const logHelp = `LOGS
↑ / ↓       Browse logs
Enter       Inspect the selected event
/           Search text
f           Cycle through log levels
Space       Pause or resume the live view
End         Return to the latest logs
j / s / v   Inspect JSON, inspect SQL, or show raw output
y           Copy the selected log
p           Copy the selected log as a prompt for an AI agent
w           Save the matching logs to a file
o           Open the app or job in the Azure portal
m           Insert a time marker
q           Quit from the log view

EVENT DETAILS
j / s / v   Switch formats for an event opened with Enter
y           Copy the shown JSON, SQL or raw text
↑ / ↓       Scroll the details
Space / u   Page down or up
g / G       Jump to the start or end
← / →       Browse events when opened with j or s
Esc         Return to the log
z           Expand details when using split panes

ANYWHERE
Ctrl+S      Copy a screenshot to the clipboard
`

const pickerHelp = `RESOURCE LISTS
Type        Filter the list
↑ / ↓       Move the selection
Enter       Select the resource or focus the saved logs
Tab         Switch between the list and logs
z           With logs focused, toggle full-width display
F2          Open execution history for the selected job
F5          Refresh the execution list
Ctrl+O      Open the selected item in the Azure portal
Esc         Clear the list filter or go back

JOB LOGS
h           Open execution history from live logs
c           Switch containers in live logs
b           Return focus to the execution list

`

type helpView struct {
	body viewport.Model
	text string
}

func newHelp(width, height int, text string) *helpView {
	h := &helpView{body: viewport.New(1, 1), text: text}
	h.resize(width, height)
	return h
}

func (h *helpView) resize(width, height int) {
	h.body.Width, h.body.Height = max(1, width), max(0, height-2)
	h.body.SetContent(ansi.Hardwrap(h.text, h.body.Width, true))
}

func (h *helpView) view() string {
	title := ansi.Truncate(titleStyle.Render("Keyboard shortcuts"), h.body.Width, "…")
	if h.body.Height == 0 {
		return title
	}
	return title + "\n" + h.body.View() + "\n" + ansi.Truncate(helpLine("Esc / ? Close  ↑↓ Scroll"), h.body.Width, "…")
}
