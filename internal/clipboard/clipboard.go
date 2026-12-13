// Package clipboard reads and writes the desktop clipboard with the native
// command-line tools for the current OS and display server.
package clipboard

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Backend is the only clipboard surface the sync engine needs.
type Backend interface {
	Read() (string, error)
	Write(text string) error
}

// Detect chooses the right backend for this machine. It does not run the
// tools; it only checks that they exist so a missing package can be reported
// clearly instead of failing later on every sync.
func Detect() (Backend, error) {
	switch runtime.GOOS {
	case "darwin":
		if err := requireTools("pbpaste", "pbcopy"); err != nil {
			return nil, err
		}
		return commandBackend{
			name:  "pbpaste / pbcopy",
			reads: [][]string{{"pbpaste"}},
			write: []string{"pbcopy"},
		}, nil

	case "linux":
		if IsWayland() {
			// wl-paste adds a newline unless told not to, which would change
			// the copied text. wl-copy reads the new text from stdin.
			if err := requireTools("wl-paste", "wl-copy"); err != nil {
				return nil, fmt.Errorf("Wayland clipboard tools missing (install wl-clipboard: sudo pacman -S wl-clipboard): %w", err)
			}
			// Ask for text MIME types explicitly so an image or file selection
			// is never sent as clipboard "text".
			return commandBackend{
				name: "wl-paste / wl-copy",
				reads: [][]string{
					{"wl-paste", "--no-newline", "--type", "text/plain;charset=utf-8"},
					{"wl-paste", "--no-newline", "--type", "text/plain"},
				},
				write: []string{"wl-copy"},
			}, nil
		}

		// X11, or a session where Wayland detection was inconclusive.
		if hasTool("xclip") {
			return commandBackend{
				name: "xclip",
				reads: [][]string{
					{"xclip", "-selection", "clipboard", "-o", "-t", "UTF8_STRING"},
					{"xclip", "-selection", "clipboard", "-o", "-t", "text/plain"},
				},
				write: []string{"xclip", "-selection", "clipboard", "-i"},
			}, nil
		}
		if hasTool("xsel") {
			return commandBackend{
				name:  "xsel",
				reads: [][]string{{"xsel", "--clipboard", "--output"}},
				write: []string{"xsel", "--clipboard", "--input"},
			}, nil
		}
		return nil, errors.New("no X11 clipboard tool found (install one: sudo pacman -S xclip, or sudo pacman -S xsel)")

	default:
		return nil, fmt.Errorf("unsupported operating system: %s", runtime.GOOS)
	}
}

// IsWayland reports whether this Linux session uses Wayland. On a Wayland
// desktop the X11 tools only see XWayland, so wl-clipboard is the correct
// choice for real system-wide copy/paste.
func IsWayland() bool {
	return runtime.GOOS == "linux" &&
		(os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland")
}

type commandBackend struct {
	name  string
	reads [][]string
	write []string
}

// Name is used by the UI to show which tools are active.
func (b commandBackend) Name() string { return b.name }

// Read tries each text target in order. The fallbacks exist because Wayland
// and X11 clients differ in which text MIME type they advertise.
func (b commandBackend) Read() (string, error) {
	var lastErr error
	for _, line := range b.reads {
		out, err := exec.Command(line[0], line[1:]...).Output()
		if err == nil {
			return string(out), nil
		}
		lastErr = commandError(line[0], err)
	}
	return "", lastErr
}

func (b commandBackend) Write(text string) error {
	cmd := exec.Command(b.write[0], b.write[1:]...)
	cmd.Stdin = strings.NewReader(text)
	if out, err := cmd.CombinedOutput(); err != nil {
		// Only the tool's own output is included; the clipboard text is never
		// put in an error or log line.
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("%s failed: %w", b.write[0], err)
		}
		return fmt.Errorf("%s failed: %s", b.write[0], msg)
	}
	return nil
}

func commandError(tool string, err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if msg := strings.TrimSpace(string(exitErr.Stderr)); msg != "" {
			return fmt.Errorf("%s failed: %s", tool, msg)
		}
	}
	return fmt.Errorf("%s failed: %w", tool, err)
}

func requireTools(names ...string) error {
	for _, name := range names {
		if !hasTool(name) {
			return fmt.Errorf("required clipboard tool %q was not found in PATH", name)
		}
	}
	return nil
}

func hasTool(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
