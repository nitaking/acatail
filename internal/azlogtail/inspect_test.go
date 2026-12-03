package azlogtail

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestInspectorKeepsReadingPositionOnResize(t *testing.T) {
	// Arrange
	v := newViewer(options{}, nil)
	v.history.add(logEntry{sql: strings.Repeat("x", 48) + "ANCHOR" +
		strings.Repeat("y", 48) + "\n\nlast line"})
	v.Update(tea.WindowSizeMsg{Width: 48, Height: 4})
	v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})

	// Act
	v.Update(tea.KeyMsg{Type: tea.KeyDown})
	before := v.View()
	v.Update(tea.WindowSizeMsg{Width: 32, Height: 4})
	narrow := v.View()
	v.Update(tea.WindowSizeMsg{Width: 48, Height: 10})
	expanded := v.View()
	v.Update(tea.WindowSizeMsg{Width: 48, Height: 2})
	v.Update(tea.KeyMsg{Type: tea.KeyDown})
	v.Update(tea.WindowSizeMsg{Width: 48, Height: 4})
	restored := v.View()

	// Assert
	if !strings.Contains(before, "\nANCHOR") || !strings.Contains(narrow, "\n"+strings.Repeat("x", 16)+"ANCHOR") ||
		!strings.Contains(expanded, "\n"+strings.Repeat("x", 48)) || restored != before {
		t.Fatalf("resize lost the reading position:\nbefore:\n%s\nnarrow:\n%s\nexpanded:\n%s\nrestored:\n%s",
			before, narrow, expanded, restored)
	}
}

func TestInspectorJumpsToEntryBoundaries(t *testing.T) {
	// Arrange
	v := newViewer(options{}, nil)
	v.history.add(logEntry{isJSON: true, raw: `{"older":true}`})
	v.history.add(logEntry{isJSON: true, raw: `{"first":"a","middle":[1,2,3],"last":"z"}`})
	v.Update(tea.WindowSizeMsg{Width: 48, Height: 4})
	v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})

	// Act
	v.Update(tea.KeyMsg{Type: tea.KeyEnd})
	end := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyHome})
	start := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyEnd})
	v.Update(tea.KeyMsg{Type: tea.KeyLeft})
	older := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyRight})
	newer := v.View()

	// Assert
	if !strings.Contains(end, "Lines 8–9/9") || !strings.Contains(end, `"last": "z"`) {
		t.Fatalf("End should show the final JSON lines and their position:\n%s", end)
	}
	if !strings.Contains(start, "Lines 1–2/9") || !strings.Contains(start, `"first": "a"`) ||
		!strings.Contains(older, "Lines 1–2/3") || !strings.Contains(older, `"older": true`) || newer != start {
		t.Fatalf("Home and event navigation should show the start of the entry:\n%s\n%s\n%s", start, older, newer)
	}
}

func TestJSONInspectorPagesWithoutNavigationKeys(t *testing.T) {
	// Arrange
	v := newViewer(options{}, nil)
	v.history.add(parseLog(`{"first":1,"second":2,"third":3,"fourth":4,"last":5}`))
	v.Update(tea.WindowSizeMsg{Width: 42, Height: 4})
	key := func(r rune) { v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}) }

	// Act
	key('j')
	start := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	nextPage := v.View()
	key('u')
	previousPage := v.View()
	key('G')
	end := v.View()
	key('g')

	// Assert
	if !strings.Contains(nextPage, "Lines 3–4/7") || !strings.Contains(end, `"last": 5`) {
		t.Fatalf("expected the next page and last page:\n%s\n%s", nextPage, end)
	}
	if previousPage != start || v.View() != start {
		t.Fatal("u and g should return to the first page")
	}
}

func TestJSONInspectorFoldsSQLAndOpensSameEvent(t *testing.T) {
	// Arrange: the newest event has no SQL, so selecting the older event matters.
	v := newViewer(options{}, nil)
	v.history.add(parseLog(`{"msg":"query","rows":145831,"sql":"WITH target AS (\n  SELECT id\n)\nSELECT id FROM target","duration":42}`))
	v.history.add(parseLog(`{"msg":"completed"}`))

	// Act
	v.Update(tea.KeyMsg{Type: tea.KeyUp})
	v.Update(tea.KeyMsg{Type: tea.KeyEnter})
	jsonView := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	sqlView := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	rawView := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Assert
	if !strings.Contains(jsonView, `[s: view formatted SQL]`) || !strings.Contains(jsonView, `"rows": 145831`) ||
		strings.Contains(jsonView, "WITH target") {
		t.Fatalf("expected the SQL field to be folded in JSON:\n%s", jsonView)
	}
	if !strings.Contains(sqlView, "\n  SELECT id ") || !strings.Contains(rawView, `(\n  SELECT id\n)`) {
		t.Fatalf("expected SQL and raw views of the same event:\n%s\n%s", sqlView, rawView)
	}
	if v.inspector != nil || !v.paused || v.offset != 1 {
		t.Fatal("Esc should return to the selected event")
	}
}
