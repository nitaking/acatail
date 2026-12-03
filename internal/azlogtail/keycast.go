package azlogtail

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// keycast shows the keys pressed on an extra bottom line, so a screen
// recording such as docs/demo.gif shows what was typed. AZLOGTAIL_KEYCAST=1
// turns it on.
type keycast struct {
	inner tea.Model
	keys  []string // newest last; typed text is merged into one entry
	typed bool     // the last entry is typed text
	width int
}

const keycastKeys = 6

func (k *keycast) Init() tea.Cmd { return k.inner.Init() }

func (k *keycast) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		k.width = msg.Width
		msg.Height = max(1, msg.Height-1)
		_, cmd := k.inner.Update(msg)
		return k, cmd
	case tea.KeyMsg:
		k.record(msg)
	}
	_, cmd := k.inner.Update(msg)
	return k, cmd
}

func (k *keycast) record(msg tea.KeyMsg) {
	if msg.Type == tea.KeyRunes && !msg.Alt {
		if k.typed {
			k.keys[len(k.keys)-1] += string(msg.Runes)
		} else {
			k.keys = append(k.keys, string(msg.Runes))
		}
		k.typed = true
	} else {
		k.keys = append(k.keys, keycastName(msg))
		k.typed = false
	}
	k.keys = k.keys[max(0, len(k.keys)-keycastKeys):]
}

func keycastName(msg tea.KeyMsg) string {
	switch msg.Type {
	case tea.KeyEnter:
		return "⏎ Enter"
	case tea.KeyEsc:
		return "Esc"
	case tea.KeyUp:
		return "↑"
	case tea.KeyDown:
		return "↓"
	case tea.KeyLeft:
		return "←"
	case tea.KeyRight:
		return "→"
	case tea.KeyTab:
		return "Tab"
	case tea.KeySpace:
		return "Space"
	}
	return msg.String()
}

var (
	keycastStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("252")).Background(lipgloss.Color("238")).Padding(0, 1)
	keycastLatest = keycastStyle.Bold(true).Foreground(lipgloss.Color("16")).Background(lipgloss.Color("221"))
)

func (k *keycast) View() string {
	parts := make([]string, len(k.keys))
	for i, key := range k.keys {
		style := keycastStyle
		if i == len(k.keys)-1 {
			style = keycastLatest
		}
		parts[i] = style.Render(key)
	}
	line := ansi.Truncate(strings.Join(parts, " "), k.width, "")
	return k.inner.View() + "\n" + lipgloss.PlaceHorizontal(k.width, lipgloss.Right, line)
}
