package azlogtail

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

type level uint8

const (
	unknown level = iota
	debug
	info
	warn
	failure
)

func (l level) String() string {
	return [...]string{"UNKNOWN", "DEBUG", "INFO", "WARN", "ERROR"}[l]
}

func parseLevel(value string) level {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "TRACE", "DEBUG":
		return debug
	case "INFO", "INFORMATION", "INFORMATIONAL", "NOTICE":
		return info
	case "WARN", "WARNING":
		return warn
	case "ERR", "ERROR", "FATAL", "CRITICAL", "PANIC", "ALERT", "EMERGENCY":
		return failure
	default:
		return unknown
	}
}

type logEntry struct {
	timestamp string
	level     level
	message   string
	fields    string // other JSON fields as "key=value", shown after the message
	sql       string // the decoded SQL field, with its line breaks preserved
	raw       string
	source    string // "[container] " prefix for saved logs
	isJSON    bool   // raw contains a JSON object or array
	mark      bool   // a separator the user inserted with m
}

func parseLog(line string) logEntry {
	e := logEntry{timestamp: "--:--:--"}
	var envelope struct {
		Log       *string
		TimeStamp string
	}
	if json.Unmarshal([]byte(line), &envelope) == nil && envelope.Log != nil && envelope.TimeStamp != "" {
		line = *envelope.Log
		if t, err := time.Parse(time.RFC3339Nano, envelope.TimeStamp); err == nil {
			e.timestamp = t.UTC().Format("15:04:05")
		}
	}
	e.raw = terminalText(line)
	e.message = e.raw
	if strings.HasPrefix(strings.TrimSpace(e.raw), "[") {
		e.isJSON = json.Valid([]byte(e.raw))
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(line), &fields) == nil {
		e.isJSON = fields != nil
		for _, key := range []string{"level", "severity", "logLevel", "Level", "Severity"} {
			if l := parseLevel(stringField(fields[key])); l != unknown {
				e.level = l
				break
			}
		}
		messageKey := ""
		for _, key := range []string{"message", "msg", "Message"} {
			if text := stringField(fields[key]); text != "" {
				e.message, messageKey = terminalText(text), key
				break
			}
		}
		if sql := stringField(fields["sql"]); sql != "" {
			e.sql = strings.TrimSpace(cleanTerminalText(sql, true))
		}
		if e.sql != "" && messageKey == "" {
			e.message = "SQL statement"
		}
		if messageKey != "" || e.sql != "" {
			e.fields = extraFields(fields, messageKey, e.sql != "")
		}
	}
	return e
}

// extraFields lists the fields other than the message and the level, so the
// message view still shows context such as a table name or request ID.
func extraFields(fields map[string]json.RawMessage, messageKey string, hasSQL bool) string {
	skip := map[string]bool{messageKey: true, "level": true, "severity": true, "logLevel": true, "Level": true, "Severity": true,
		"time": true, "timestamp": true, "ts": true, "@timestamp": true}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		if !skip[key] && !(key == "sql" && hasSQL) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		value := stringField(fields[key])
		if value == "" {
			value = string(fields[key])
		}
		parts = append(parts, terminalText(key+"="+value))
	}
	return strings.Join(parts, " ")
}

func stringField(value json.RawMessage) string {
	var text string
	_ = json.Unmarshal(value, &text)
	return text
}

func terminalText(text string) string {
	return cleanTerminalText(text, false)
}

func cleanTerminalText(text string, multiline bool) string {
	if multiline {
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\t", "    ")
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '\t':
			if multiline && r == '\n' {
				return r
			}
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, ansi.Strip(text))
}

const (
	historyLines = 1000
	historyBytes = 8 << 20
)

type history struct {
	entries  []logEntry
	bytes    int
	received int // excludes user-inserted markers
}

func entryBytes(e logEntry) int {
	return len(e.raw) + len(e.message) + len(e.fields) + len(e.sql) + len(e.source)
}

func (h *history) add(e logEntry) {
	if !e.mark {
		h.received++
	}
	h.entries = append(h.entries, e)
	h.bytes += entryBytes(e)
	for len(h.entries) > historyLines || h.bytes > historyBytes {
		h.bytes -= entryBytes(h.entries[0])
		h.entries[0] = logEntry{}
		h.entries = h.entries[1:]
	}
}
