package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"golang.org/x/sys/unix"
)

func shortPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && (path == home || strings.HasPrefix(path, home+"/")) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func scopedPath(scope, key string) string {
	display, err := filepath.Rel(scope, key)
	if err != nil {
		return key
	}
	return display
}

func terminal(out *os.File) bool {
	_, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

func styled(out *os.File, style lipgloss.Style, s string) string {
	if _, off := os.LookupEnv("NO_COLOR"); off || os.Getenv("TERM") == "dumb" || !terminal(out) {
		return s
	}
	return style.Render(s)
}

var (
	headingStyle = lipgloss.NewStyle().Bold(true)
	detailStyle  = lipgloss.NewStyle().Faint(true)
	storeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true)
	successStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true)
	warningStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)
	failureStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
)

func say(message string) { fmt.Fprintln(os.Stdout, message) }

func field(label, value string) {
	say(styled(os.Stdout, headingStyle, label+": ") + styled(os.Stdout, storeStyle, value))
}

func warn(message string) { fmt.Fprintln(os.Stderr, styled(os.Stderr, warningStyle, message)) }
func fail(message string) { fmt.Fprintln(os.Stderr, styled(os.Stderr, failureStyle, message)) }

type groupMarker struct {
	symbol string
	style  lipgloss.Style
}

var (
	successMarker = groupMarker{"✓", successStyle}
	issueMarker   = groupMarker{"!", warningStyle}
	neutralMarker = groupMarker{"○", detailStyle}
	failureMarker = groupMarker{"✗", failureStyle}
)

func printGroup(title string, paths []string, isError bool) {
	if isError {
		writeGroup(os.Stderr, title, paths, failureMarker)
	} else {
		writeGroup(os.Stdout, title, paths, successMarker)
	}
}

func writeGroup(out *os.File, title string, paths []string, marker groupMarker) {
	if len(paths) == 0 {
		return
	}
	prefix, indent := "", "  "
	if terminal(out) {
		prefix = styled(out, marker.style, marker.symbol) + " "
		indent = "    "
	}
	fmt.Fprintln(out, prefix+styled(out, headingStyle, title), styled(out, detailStyle, fmt.Sprintf("(%d)", len(paths))))
	for _, path := range paths {
		fmt.Fprintln(out, indent+path)
	}
}
