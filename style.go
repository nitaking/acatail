package main

import (
	"hash/fnv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Colors follow the usual log viewer conventions: red errors, yellow warnings,
// dim timestamps, and a stable hashed color per container (as stern does).
// lipgloss drops them when the output is not a color terminal.
var (
	dimStyle      = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "245", Dark: "243"})
	titleStyle    = lipgloss.NewStyle().Bold(true)
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "25", Dark: "117"})
	activeStyle   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "28", Dark: "114"})
	// Search matches: bold orange like k9s, so they stand out from level colors.
	matchStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "166", Dark: "209"})
	fieldStyle = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "25", Dark: "75"})
	errorText  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "160", Dark: "203"})
	keyStyle   = lipgloss.NewStyle().Bold(true)

	levelStyles = map[level]lipgloss.Style{
		unknown: dimStyle,
		debug:   lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "245", Dark: "246"}),
		info:    lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "28", Dark: "114"}),
		warn:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "130", Dark: "221"}),
		failure: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "160", Dark: "203"}),
	}

	badgeBase   = lipgloss.NewStyle().Bold(true).Padding(0, 1)
	statusBadge = map[string]lipgloss.Color{
		"LIVE": "35", "DEMO": "35", "HISTORY": "33", "PAUSED": "178",
		"WAITING": "240", "LOADING": "240", "ENDED": "240", "ERROR": "160",
	}

	// No red here: a red container name would read as an error (as copilot notes).
	sourcePalette = []lipgloss.AdaptiveColor{
		{Light: "31", Dark: "81"}, {Light: "127", Dark: "213"}, {Light: "28", Dark: "120"},
		{Light: "130", Dark: "215"}, {Light: "61", Dark: "141"}, {Light: "30", Dark: "79"},
	}
)

func badge(status string) string {
	return badgeBase.Background(statusBadge[status]).Foreground(lipgloss.Color("231")).Render(status)
}

// sourceStyle gives each container or replica name the same color every time.
func sourceStyle(name string) lipgloss.Style {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return lipgloss.NewStyle().Foreground(sourcePalette[h.Sum32()%uint32(len(sourcePalette))])
}

// highlight marks case-insensitive occurrences of query in plain text.
func highlight(text, query string, base lipgloss.Style) string {
	if query == "" {
		return base.Render(text)
	}
	lower := strings.ToLower(text)
	var b strings.Builder
	for {
		i := strings.Index(lower, query)
		// Lowercasing can change byte lengths outside ASCII; fall back to no highlight.
		if i < 0 || len(lower) != len(text) {
			b.WriteString(base.Render(text))
			return b.String()
		}
		b.WriteString(base.Render(text[:i]))
		b.WriteString(matchStyle.Render(text[i : i+len(query)]))
		text, lower = text[i+len(query):], lower[i+len(query):]
	}
}

// statusStyle colors a job execution status, as lazydocker colors containers.
func statusStyle(detail string) lipgloss.Style {
	switch {
	case strings.Contains(detail, "Succeeded"):
		return activeStyle
	case strings.Contains(detail, "Failed"), strings.Contains(detail, "Degraded"):
		return errorText
	case strings.Contains(detail, "Running"), strings.Contains(detail, "Processing"):
		return selectedStyle.UnsetBold()
	case strings.Contains(detail, "Stopped"):
		return levelStyles[warn].UnsetBold()
	}
	return dimStyle
}

// styleFields colors the keys of "key=value" pairs and of JSON "key": pairs.
func styleFields(text, query string, base lipgloss.Style) string {
	var b strings.Builder
	for text != "" {
		start, end := nextKey(text)
		if start < 0 {
			break
		}
		b.WriteString(highlight(text[:start], query, base))
		b.WriteString(highlight(text[start:end], query, fieldStyle))
		text = text[end:]
	}
	b.WriteString(highlight(text, query, base))
	return b.String()
}

// nextKey finds the next `"key":` or `key=` in text.
func nextKey(text string) (int, int) {
	for i := 0; i < len(text); i++ {
		if text[i] == '"' && (i == 0 || text[i-1] == '{' || text[i-1] == ',' || text[i-1] == ' ') {
			if j := strings.IndexByte(text[i+1:], '"'); j >= 0 && i+j+2 < len(text) && text[i+j+2] == ':' {
				return i, i + j + 3
			}
		}
		if (i == 0 || text[i-1] == ' ') && isKeyByte(text[i]) {
			j := i
			for j < len(text) && isKeyByte(text[j]) {
				j++
			}
			if j < len(text) && text[j] == '=' && j > i {
				return i, j + 1
			}
		}
	}
	return -1, -1
}

func isKeyByte(c byte) bool {
	return c == '_' || c == '.' || c == '-' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// helpLine renders "key Action  key Action" with the keys in bold.
func helpLine(help string) string {
	parts := strings.Split(help, "  ")
	for i, part := range parts {
		if key, action, ok := strings.Cut(part, " "); ok && key != "" {
			parts[i] = keyStyle.Render(key) + " " + dimStyle.Render(action)
		} else {
			parts[i] = dimStyle.Render(part)
		}
	}
	return strings.Join(parts, "  ")
}
