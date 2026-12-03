package azlogtail

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"

	"github.com/atotto/clipboard"
	"github.com/aymanbagabas/go-osc52/v2"
	tea "github.com/charmbracelet/bubbletea"
)

// copyText puts text on the clipboard. Over SSH, or when no clipboard command
// is available, it asks the terminal to do it with OSC 52 instead.
var copyText = func(text string) error {
	if os.Getenv("SSH_TTY") == "" && os.Getenv("SSH_CONNECTION") == "" && clipboard.WriteAll(text) == nil {
		return nil
	}
	return writeOSC52(os.Stdout, text)
}

func writeOSC52(w io.Writer, text string) error {
	seq := osc52.New(text)
	switch {
	case os.Getenv("TMUX") != "":
		seq = seq.Tmux()
	case os.Getenv("STY") != "":
		seq = seq.Screen()
	}
	_, err := seq.WriteTo(w)
	return err
}

// copyCmd copies text and reports what was copied.
func copyCmd(text, what string) tea.Cmd {
	if err := copyText(text); err != nil {
		return noticeError(fmt.Errorf("copy %s: %w", what, err))
	}
	return notice("Copied %s", what)
}

// copyImage puts a PNG image on the clipboard with the system's own tool.
// Terminals cannot receive images over OSC 52, so this fails over SSH.
var copyImage = func(pngData []byte) error {
	if os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != "" {
		return errors.New("the clipboard is on another computer over SSH")
	}
	file, err := os.CreateTemp("", "acatail-*.png")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(pngData); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "darwin":
		cmd = exec.Command("osascript", "-e", `on run argv`, "-e",
			`set the clipboard to (read (POSIX file (item 1 of argv)) as «class PNGf»)`, "-e", `end run`, file.Name())
	case os.Getenv("WAYLAND_DISPLAY") != "":
		cmd = exec.Command("wl-copy", "--type", "image/png")
	default:
		cmd = exec.Command("xclip", "-selection", "clipboard", "-t", "image/png", "-i", file.Name())
	}
	if cmd.Args[0] == "wl-copy" {
		cmd.Stdin = bytes.NewReader(pngData)
	}
	// xclip and wl-copy stay in the background to serve the clipboard, so
	// their output is not captured: reading it would wait for them to exit.
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	return nil
}
