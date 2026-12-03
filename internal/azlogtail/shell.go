package azlogtail

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// noticeMsg is a short message, such as where a file was saved, that the
// shell shows on the bottom line for a few seconds.
type noticeMsg struct {
	text string
	err  bool
}

type noticeExpired int

const noticeTime = 4 * time.Second

func notice(format string, args ...any) tea.Cmd {
	text := fmt.Sprintf(format, args...)
	return func() tea.Msg { return noticeMsg{text: text} }
}

func noticeError(err error) tea.Cmd {
	return func() tea.Msg { return noticeMsg{text: err.Error(), err: true} }
}

// shell wraps the root model. It shows notices over the bottom line and saves
// a screenshot to the clipboard with Ctrl+S.
type shell struct {
	inner         tea.Model
	notice        noticeMsg
	noticeID      int
	width, height int
	now           func() time.Time
	dir           string // where screenshots go; the working directory when empty
}

func withShell(m tea.Model) *shell { return &shell{inner: m, now: time.Now} }

func (s *shell) Init() tea.Cmd { return s.inner.Init() }

func (s *shell) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width, s.height = msg.Width, msg.Height
	case noticeMsg:
		s.notice = msg
		s.noticeID++
		id := s.noticeID
		return s, tea.Tick(noticeTime, func(time.Time) tea.Msg { return noticeExpired(id) })
	case noticeExpired:
		if int(msg) == s.noticeID {
			s.notice = noticeMsg{}
		}
		return s, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+s" {
			return s, s.screenshot()
		}
	}
	_, cmd := s.inner.Update(msg)
	return s, cmd
}

func (s *shell) screenshot() tea.Cmd {
	view, width, height, dir, now := s.inner.View(), s.width, s.height, s.dir, s.now()
	dark := lipgloss.HasDarkBackground()
	return func() tea.Msg {
		data, err := renderPNG(view, width, height, dark)
		if err != nil {
			return noticeMsg{text: "screenshot: " + err.Error(), err: true}
		}
		copyErr := copyImage(data)
		if copyErr == nil {
			return noticeMsg{text: "Copied a screenshot to the clipboard"}
		}
		// Without a clipboard, such as over SSH, the image goes to a file.
		path, err := saveFile(dir, invokedName()+"-"+now.Format("20060102-150405")+".png", data)
		if err != nil {
			return noticeMsg{text: fmt.Sprintf("screenshot: %v; save: %v", copyErr, err), err: true}
		}
		return noticeMsg{text: "Saved a screenshot to " + path}
	}
}

func (s *shell) View() string {
	view := s.inner.View()
	if s.notice.text == "" {
		return view
	}
	style := keycastLatest
	if s.notice.err {
		style = badgeBase.Background(lipgloss.Color("160")).Foreground(lipgloss.Color("231"))
	}
	line := ansi.Truncate(style.Render(terminalText(s.notice.text)), max(1, s.width), "…")
	lines := strings.Split(view, "\n")
	lines[len(lines)-1] = line
	return strings.Join(lines, "\n")
}

// saveFile writes data to name in dir, or in the working directory when dir is
// empty, and returns the full path.
func saveFile(dir, name string, data []byte) (string, error) {
	if dir == "" {
		var err error
		if dir, err = os.Getwd(); err != nil {
			return "", err
		}
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// fileSafe turns a resource or execution name into part of a file name.
func fileSafe(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, name)
}
