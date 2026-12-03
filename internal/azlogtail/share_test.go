package azlogtail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func key(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

func stubClipboard(t *testing.T) *string {
	t.Helper()
	var copied string
	original := copyText
	copyText = func(text string) error { copied = text; return nil }
	t.Cleanup(func() { copyText = original })
	return &copied
}

func runCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestDirectJobOptions(t *testing.T) {
	// Act
	execution, err := parseArgs([]string{"nightly", "-g", "batch", "--execution", "nightly-x1y2"}, io.Discard)
	live, liveErr := parseArgs([]string{"nightly", "-g", "batch", "--job", "--container", "worker"}, io.Discard)
	_, missingGroup := parseArgs([]string{"nightly", "--execution", "nightly-x1y2"}, io.Discard)

	// Assert
	if err != nil || !execution.job || execution.historyExecution != "nightly-x1y2" || execution.app != "nightly" {
		t.Fatalf("--execution should open the job's saved logs: %+v, %v", execution, err)
	}
	if liveErr != nil || !live.job || live.historyExecution != "" || !strings.Contains(strings.Join(live.azureArgs(), " "), "job logs show") {
		t.Fatalf("--job should follow the job's live logs: %+v, %v", live, liveErr)
	}
	if missingGroup == nil {
		t.Fatal("--execution without a resource group should fail")
	}
}

func TestPortalURL(t *testing.T) {
	sub := "00000000-0000-0000-0000-000000000001"
	for _, tc := range []struct {
		target portalTarget
		want   string
	}{
		{portalTarget{subscription: sub}, "https://portal.azure.com/#@/resource/subscriptions/" + sub + "/overview"},
		{portalTarget{subscription: sub, group: "web", name: "api"},
			"https://portal.azure.com/#@/resource/subscriptions/" + sub + "/resourceGroups/web/providers/Microsoft.App/containerApps/api/overview"},
		{portalTarget{subscription: sub, group: "batch", name: "nightly", job: true},
			"https://portal.azure.com/#@/resource/subscriptions/" + sub + "/resourceGroups/batch/providers/Microsoft.App/jobs/nightly/overview"},
	} {
		if got := tc.target.url(); got != tc.want {
			t.Errorf("url() = %s, want %s", got, tc.want)
		}
	}
}

func TestPickerPortalTargetFollowsSelection(t *testing.T) {
	// Arrange
	p := newPicker(context.Background(), demoAzure, options{})
	p.subscription = choice{name: "Prod", id: "sub-id"}
	p.kind = "jobs"
	p.lists[p.currentReq().key()] = []choice{{name: "nightly", detail: "batch"}}

	// Act
	job, ok := p.portalTarget()
	msg := runCmd(openPortal(context.Background(), demoAzure, job))

	// Assert
	if !ok || job != (portalTarget{subscription: "sub-id", group: "batch", name: "nightly", job: true}) {
		t.Fatalf("portal target = %+v, %v", job, ok)
	}
	if n, ok := msg.(noticeMsg); !ok || !n.err || !strings.Contains(n.text, "demo") {
		t.Fatalf("demo mode should not open the portal: %#v", msg)
	}
}

func TestViewerCopiesSelectedLogAndInspectedText(t *testing.T) {
	// Arrange
	copied := stubClipboard(t)
	v := newViewer(options{}, nil)
	v.history.add(parseLog(`{"level":"info","message":"first"}`))
	v.history.add(parseLog(`{"level":"error","message":"second"}`))
	v.Update(key(' ')) // pause
	v.Update(tea.KeyMsg{Type: tea.KeyUp})

	// Act
	listMsg := runCmd(func() tea.Cmd { _, cmd := v.Update(key('y')); return cmd }())
	listCopy := *copied
	v.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCmd(func() tea.Cmd { _, cmd := v.Update(key('y')); return cmd }())

	// Assert
	if listCopy != `{"level":"info","message":"first"}` {
		t.Fatalf("y should copy the selected log's original line, got %q", listCopy)
	}
	if n, ok := listMsg.(noticeMsg); !ok || n.err {
		t.Fatalf("copy should report success: %#v", listMsg)
	}
	if !strings.Contains(*copied, "\n  \"message\": \"first\"") {
		t.Fatalf("y in the details should copy the indented JSON, got %q", *copied)
	}
}

func TestViewerSavesMatchingLogs(t *testing.T) {
	// Arrange
	t.Chdir(t.TempDir())
	v := newViewer(options{app: "api", group: "web"}, nil)
	for _, line := range []string{`{"level":"info","message":"ok"}`, `{"level":"error","message":"boom"}`} {
		e := parseLog(line)
		e.timestamp = "10:00:00"
		v.history.add(e)
	}
	v.Update(key('f'))
	v.Update(key('f'))
	v.Update(key('f')) // errors only

	// Act
	_, cmd := v.Update(key('w'))
	msg := runCmd(cmd)

	// Assert
	files, _ := filepath.Glob("azlogtail-api-*.log")
	if len(files) != 1 {
		t.Fatalf("expected one saved log file, got %v (%#v)", files, msg)
	}
	data, _ := os.ReadFile(files[0])
	if string(data) != "10:00:00 {\"level\":\"error\",\"message\":\"boom\"}\n" {
		t.Fatalf("saved logs = %q", data)
	}
	if n, ok := msg.(noticeMsg); !ok || !strings.Contains(n.text, "Saved 1 logs") {
		t.Fatalf("save should report the file: %#v", msg)
	}
}

func TestShellCopiesScreenshotAndShowsNotice(t *testing.T) {
	// Arrange
	var copied []byte
	original := copyImage
	copyImage = func(data []byte) error { copied = data; return nil }
	t.Cleanup(func() { copyImage = original })
	s := withShell(screen("\x1b[1;38;5;203mERROR\x1b[0m a<b 日本\nlast line"))
	s.dir = t.TempDir()
	s.Update(tea.WindowSizeMsg{Width: 20, Height: 2})

	// Act
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	s.Update(runCmd(cmd))
	shown := s.View()
	s.Update(noticeExpired(s.noticeID))

	// Assert
	img, err := png.Decode(bytes.NewReader(copied))
	if err != nil {
		t.Fatalf("the clipboard should get a PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() <= b.Dy() || b.Dx() < 20*10 {
		t.Fatalf("a 20x2 screen should give a wide image, got %v", b)
	}
	if files, _ := os.ReadDir(s.dir); len(files) != 0 {
		t.Fatalf("a copied screenshot should not be saved: %v", files)
	}
	if !strings.Contains(shown, "Copied a") || strings.Contains(shown, "last line") {
		t.Fatalf("the notice should replace the bottom line:\n%s", shown)
	}
	if s.View() != "\x1b[1;38;5;203mERROR\x1b[0m a<b 日本\nlast line" {
		t.Fatal("the notice should disappear after it expires")
	}
}

func TestShellSavesScreenshotWithoutClipboard(t *testing.T) {
	// Arrange
	original := copyImage
	copyImage = func([]byte) error { return errors.New("no clipboard") }
	t.Cleanup(func() { copyImage = original })
	s := withShell(screen("hello"))
	s.dir = t.TempDir()
	s.now = func() time.Time { return time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC) }

	// Act
	msg := runCmd(s.screenshot())

	// Assert
	path := filepath.Join(s.dir, "azlogtail-20261203-093000.png")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if n, ok := msg.(noticeMsg); !ok || n.text != "Saved a screenshot to "+path {
		t.Fatalf("notice = %#v", msg)
	}
}

func TestScreenshotColors(t *testing.T) {
	data, err := renderPNG("\x1b[48;5;160m  \x1b[0m", 2, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(bytes.NewReader(data))
	if got := color.RGBAModel.Convert(img.At(shotPadding+1, shotPadding+1)); got != (color.RGBA{0xd7, 0, 0, 0xff}) {
		t.Fatalf("background 160 drawn as %v", got)
	}
	if got := color.RGBAModel.Convert(img.At(1, 1)); got != (color.RGBA{0x1e, 0x1e, 0x1e, 0xff}) {
		t.Fatalf("padding drawn as %v", got)
	}
}

type screen string

func (s screen) Init() tea.Cmd                       { return nil }
func (s screen) Update(tea.Msg) (tea.Model, tea.Cmd) { return s, nil }
func (s screen) View() string                        { return string(s) }

func TestAgentPromptDescribesSelectedLogAndContext(t *testing.T) {
	// Arrange
	copied := stubClipboard(t)
	v := newViewer(options{subscription: "sub-id", app: "nightly", group: "batch", job: true, historyExecution: "nightly-x1y2"}, nil)
	for i, line := range []string{
		`{"level":"info","message":"start"}`,
		`{"level":"debug","message":"noise"}`,
		"plain ```fenced``` text",
		`{"level":"error","message":"boom"}`,
		`{"level":"info","message":"after"}`,
	} {
		e := parseLog(line)
		e.timestamp = fmt.Sprintf("10:00:0%d", i)
		v.history.add(e)
	}
	v.Update(key(' ')) // pause
	v.Update(tea.KeyMsg{Type: tea.KeyUp})

	// Act
	msg := runCmd(func() tea.Cmd { _, cmd := v.Update(key('p')); return cmd }())

	// Assert
	prompt := *copied
	for _, want := range []string{
		"- Container Apps job: `nightly`", "- Resource group: `batch`", "- Subscription: `sub-id`",
		"- Execution: `nightly-x1y2`", "Selected log:\n\n```\n10:00:03 {\"level\":\"error\",\"message\":\"boom\"}\n```",
		"The 3 logs before it, oldest first:\n\n````\n10:00:00", "10:00:02 plain ```fenced``` text\n````",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "after") {
		t.Errorf("logs after the selected one should be left out:\n%s", prompt)
	}
	if n, ok := msg.(noticeMsg); !ok || n.err {
		t.Fatalf("copy should report success: %#v", msg)
	}
}
