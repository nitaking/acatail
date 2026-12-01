package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type inspectionFormat string

const (
	inspectSQL  inspectionFormat = "SQL"
	inspectJSON inspectionFormat = "JSON"
)

type logInspector struct {
	format  inspectionFormat
	entries []logEntry
	pos     int
	body    viewport.Model
}

func (v *viewer) openInspector(format inspectionFormat) {
	entries := v.history.entries
	if v.paused {
		entries = v.snapshot
	}
	query, skip := strings.ToLower(v.query), v.offset
	var matching []logEntry
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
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
	s.body.Width, s.body.Height = max(1, width), max(0, height-2)
	s.loadEntry()
}

func (s *logInspector) loadEntry() {
	text := fmt.Sprintf("No %s entries match the current log view.", s.format)
	if len(s.entries) > 0 {
		entry := s.entries[s.pos]
		text = entry.sql
		if s.format == inspectJSON {
			text = entry.raw
			var pretty bytes.Buffer
			if json.Indent(&pretty, []byte(text), "", "  ") == nil {
				text = strings.TrimSpace(pretty.String())
			}
		}
	}
	s.body.SetContent(ansi.Hardwrap(text, s.body.Width, true))
}

func (s *logInspector) update(key tea.KeyMsg) tea.Cmd {
	pos := s.pos
	switch key.String() {
	case "left":
		pos = min(pos+1, max(0, len(s.entries)-1))
	case "right":
		pos = max(0, pos-1)
	default:
		var cmd tea.Cmd
		s.body, cmd = s.body.Update(key)
		return cmd
	}
	if pos != s.pos {
		s.pos = pos
		s.loadEntry()
		s.body.GotoTop()
	}
	return nil
}

func (s *logInspector) view(inactive bool) string {
	title := string(s.format)
	if len(s.entries) > 0 {
		entry := s.entries[s.pos]
		title = fmt.Sprintf("%s  %d/%d  %s UTC  %s%s", s.format, s.pos+1, len(s.entries), entry.timestamp, entry.source, entry.message)
	}
	help := "Esc Logs  ↑↓ Scroll  PgUp/PgDn Page  ← Older  → Newer"
	if inactive {
		help = "Tab Focus " + string(s.format)
	}
	header := ansi.Truncate(titleStyle.Render(title), s.body.Width, "…")
	if s.body.Height == 0 {
		return header
	}
	return header + "\n" + s.body.View() + "\n" + ansi.Truncate(helpLine(help), s.body.Width, "…")
}
