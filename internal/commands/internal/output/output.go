package output

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"golang.org/x/sys/unix"
)

func ShortPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && (path == home || strings.HasPrefix(path, home+"/")) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func ScopedPath(scope, key string) string {
	display, err := filepath.Rel(scope, key)
	if err != nil {
		return key
	}
	return display
}

func Terminal(out *os.File) bool {
	_, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

func styled(out *os.File, style lipgloss.Style, s string) string {
	if _, off := os.LookupEnv("NO_COLOR"); off || os.Getenv("TERM") == "dumb" || !Terminal(out) {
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

func Say(message string) { fmt.Fprintln(os.Stdout, message) }

func Detail(message string) { Say(styled(os.Stdout, detailStyle, message)) }

func Field(label, value string) {
	Say(styled(os.Stdout, headingStyle, label+": ") + styled(os.Stdout, storeStyle, value))
}

func Warn(message string) { fmt.Fprintln(os.Stderr, styled(os.Stderr, warningStyle, message)) }
func Fail(message string) { fmt.Fprintln(os.Stderr, styled(os.Stderr, failureStyle, message)) }

type GroupMarker struct {
	symbol string
	style  lipgloss.Style
}

var (
	SuccessMarker = GroupMarker{"✓", successStyle}
	IssueMarker   = GroupMarker{"!", warningStyle}
	NeutralMarker = GroupMarker{"○", detailStyle}
	failureMarker = GroupMarker{"✗", failureStyle}
)

func PrintGroup(title string, paths []string, isError bool) {
	if isError {
		WriteGroup(os.Stderr, title, paths, failureMarker)
	} else {
		WriteGroup(os.Stdout, title, paths, SuccessMarker)
	}
}

func WriteGroup(out *os.File, title string, paths []string, marker GroupMarker) {
	if len(paths) == 0 {
		return
	}
	prefix, indent := "", "  "
	if Terminal(out) {
		prefix = styled(out, marker.style, marker.symbol) + " "
		indent = "    "
	}
	fmt.Fprintln(out, prefix+styled(out, headingStyle, title), styled(out, detailStyle, fmt.Sprintf("(%d)", len(paths))))
	for _, path := range paths {
		fmt.Fprintln(out, indent+path)
	}
}
