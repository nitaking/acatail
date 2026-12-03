package azlogtail

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type inspectionFormat string

const (
	inspectSQL  inspectionFormat = "SQL"
	inspectJSON inspectionFormat = "JSON"
	inspectRaw  inspectionFormat = "RAW"
)

type logInspector struct {
	format     inspectionFormat
	entries    []logEntry
	pos        int
	body       viewport.Model
	lineStarts []int  // byte offsets in the unwrapped inspection text
	anchor     int    // first byte on screen when the reader last scrolled
	pinned     bool   // changing format keeps the selected event
	text       string // the shown text before wrapping, for copying
}

func (v *viewer) inspectSelected() {
	entry, ok := v.selectedEntry()
	if !ok {
		return
	}
	v.pause()
	format := inspectRaw
	if entry.isJSON {
		format = inspectJSON
	}
	v.inspector = &logInspector{format: format, entries: []logEntry{entry}, pinned: true, body: viewport.New(1, 1)}
	v.inspector.resize(v.width, v.height)
}

// selectedEntry is the log under the cursor: the newest one unless the view
// is paused and scrolled. A time marker is skipped.
func (v *viewer) selectedEntry() (logEntry, bool) {
	query, skip := strings.ToLower(v.query), v.offset
	for _, entry := range slices.Backward(v.shownEntries()) {
		if !v.matches(entry, query) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if !entry.mark {
			return entry, true
		}
	}
	return logEntry{}, false
}

func (v *viewer) shownEntries() []logEntry {
	if v.paused {
		return v.snapshot
	}
	return v.history.entries
}

func (s *logInspector) setFormat(format inspectionFormat) {
	if s.format == format {
		return
	}
	s.format, s.anchor = format, 0
	s.loadEntry()
	s.body.GotoTop()
}

func (s *logInspector) inspectCurrentAs(format inspectionFormat) {
	if len(s.entries) == 0 {
		return
	}
	s.entries = []logEntry{s.entries[s.pos]}
	s.pos, s.pinned = 0, true
	s.setFormat(format)
}

func (v *viewer) openInspector(format inspectionFormat) {
	entries := v.history.entries
	if v.paused {
		entries = v.snapshot
	}
	query, skip := strings.ToLower(v.query), v.offset
	var matching []logEntry
	for _, entry := range slices.Backward(entries) {
		if !v.matches(entry, query) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if (format == inspectSQL && entry.sql != "") || (format == inspectJSON && entry.isJSON) {
			matching = append(matching, entry)
		}
	}
	v.inspector = &logInspector{format: format, entries: matching, body: viewport.New(1, 1)}
	v.inspector.resize(v.width, v.height)
}

func (s *logInspector) resize(width, height int) {
	width = max(1, width)
	s.body.Height = max(0, height-2)
	if s.body.Width != width || len(s.lineStarts) == 0 {
		s.body.Width = width
		s.loadEntry()
	}
	if s.anchor == 0 {
		s.body.GotoTop()
		return
	}
	// The previous top line can start in the middle of a newly wrapped row.
	row := sort.Search(len(s.lineStarts), func(i int) bool {
		return s.lineStarts[i] > s.anchor
	}) - 1
	s.body.SetYOffset(row)
}

func (s *logInspector) loadEntry() {
	text := fmt.Sprintf("No %s entries match the current log view.", s.format)
	if len(s.entries) > 0 {
		entry := s.entries[s.pos]
		switch s.format {
		case inspectSQL:
			text = entry.sql
			if text == "" {
				text = "This event has no SQL field."
			}
		case inspectRaw:
			text = entry.raw
		case inspectJSON:
			text = entry.raw
			var pretty bytes.Buffer
			if json.Indent(&pretty, []byte(text), "", "  ") == nil {
				text = strings.TrimSpace(pretty.String())
				if entry.sql != "" {
					lines := strings.Split(text, "\n")
					for i, line := range lines {
						if strings.HasPrefix(line, `  "sql": `) {
							lines[i] = `  "sql": "[s: view formatted SQL]"`
							if strings.HasSuffix(line, ",") {
								lines[i] += ","
							}
						}
					}
					text = strings.Join(lines, "\n")
				}
			} else {
				text = "This event is not JSON."
			}
		}
	}
	s.text = text
	wrapped := ansi.Hardwrap(text, s.body.Width, true)
	s.body.SetContent(wrapped)
	s.lineStarts = append(s.lineStarts[:0], 0)
	offset := 0
	for row, rest, found := strings.Cut(wrapped, "\n"); found; row, rest, found = strings.Cut(rest, "\n") {
		offset += len(row)
		// Hardwrap preserves the text and adds newlines. Only consume a
		// source byte when the newline was already present in the text.
		if offset < len(text) && text[offset] == '\n' {
			offset++
		}
		s.lineStarts = append(s.lineStarts, offset)
	}
}

func (s *logInspector) update(key tea.KeyMsg) tea.Cmd {
	pos := s.pos
	switch key.String() {
	case "left":
		pos = min(pos+1, max(0, len(s.entries)-1))
	case "right":
		pos = max(0, pos-1)
	case "home", "end", "g", "G", " ", "u":
		if s.body.Height > 0 {
			switch key.String() {
			case "home", "g":
				s.body.GotoTop()
			case "end", "G":
				s.body.GotoBottom()
			case " ":
				s.body.ViewDown()
			case "u":
				s.body.ViewUp()
			}
			s.anchor = s.lineStarts[s.body.YOffset]
		}
		return nil
	default:
		if s.body.Height == 0 {
			return nil
		}
		top := s.body.YOffset
		var cmd tea.Cmd
		s.body, cmd = s.body.Update(key)
		if s.body.YOffset != top {
			s.anchor = s.lineStarts[s.body.YOffset]
		}
		return cmd
	}
	if pos != s.pos {
		s.pos = pos
		s.anchor = 0
		s.loadEntry()
		s.body.GotoTop()
	}
	return nil
}

func (s *logInspector) view(inactive, canZoom bool) string {
	title := string(s.format)
	if len(s.entries) > 0 {
		entry := s.entries[s.pos]
		title = fmt.Sprintf("%s  %d/%d  %s UTC  %s%s", s.format, s.pos+1, len(s.entries), entry.timestamp, entry.source, entry.message)
	}
	back, zoom := "Esc Back", ""
	if canZoom {
		zoom = "  z Width"
	}
	help := back + zoom + "  Space/u Page  g/G Ends  ←→ Events  ↑↓ Scroll"
	if s.body.Width < 65 {
		zoom = ""
		if canZoom {
			zoom = "  z"
		}
		help = "Esc" + zoom + "  Space/u  g/G  ←→  ↑↓"
	}
	if s.pinned {
		help = "Esc Back" + zoom + "  j JSON  s SQL  v Raw  y Copy  Space/u  g/G"
	}
	if inactive {
		help = "Tab Focus " + string(s.format)
	}
	header := ansi.Truncate(titleStyle.Render(title), s.body.Width, "…")
	if s.body.Height == 0 {
		return header
	}
	if len(s.entries) > 0 {
		help = fmt.Sprintf("Lines %d–%d/%d  %s", s.body.YOffset+1,
			s.body.YOffset+s.body.VisibleLineCount(), s.body.TotalLineCount(), help)
	}
	return header + "\n" + s.body.View() + "\n" + ansi.Truncate(helpLine(help), s.body.Width, "…")
}
