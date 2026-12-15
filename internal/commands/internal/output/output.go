package output

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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

func ScopedPaths(scope string, keys []string) []string {
	paths := make([]string, len(keys))
	for i, key := range keys {
		paths[i] = ScopedPath(scope, key)
	}
	return paths
}

func Interactive() bool { return terminal(os.Stdout) }
func CanPrompt() bool   { return Interactive() && terminal(os.Stdin) }

func terminal(out *os.File) bool {
	_, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

func colorsEnabled(out *os.File) bool {
	_, off := os.LookupEnv("NO_COLOR")
	return !off && os.Getenv("TERM") != "dumb" && terminal(out)
}

func styled(out *os.File, style lipgloss.Style, s string) string {
	if !colorsEnabled(out) {
		return s
	}
	return style.Render(s)
}

var (
	headingStyle  = lipgloss.NewStyle().Bold(true)
	detailStyle   = lipgloss.NewStyle().Faint(true)
	codeStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true)
	argumentStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	flagStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("5")).Bold(true)
	successStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true)
	warningStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)
	failureStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
)

func Say(message string) { fmt.Fprintln(os.Stdout, message) }

func Detail(message string) { Prose(styled(os.Stdout, detailStyle, message)) }

// Code and ErrorCode use the color policy of the destination stream.
func Code(s string) string      { return styled(os.Stdout, codeStyle, s) }
func ErrorCode(s string) string { return styled(os.Stderr, codeStyle, s) }

func Bold(s string) string     { return styled(os.Stdout, headingStyle, s) }
func Argument(s string) string { return styled(os.Stdout, argumentStyle, s) }
func Flag(s string) string     { return styled(os.Stdout, flagStyle, s) }

func Examples(path, examples string) {
	Say(exampleBlock(os.Stdout, path, examples, 0))
}

func exampleBlock(out *os.File, path, examples string, indent int) string {
	// Use a complete palette on the tinted background, without querying the
	// terminal for its theme on every status or usage error.
	palette := fang.DefaultColorScheme(lipgloss.LightDark(true))
	base := lipgloss.NewStyle().Background(palette.Codeblock)
	command := codeStyle.Background(palette.Codeblock)
	argument := argumentStyle.Background(palette.Codeblock)
	lines := strings.Split(examples, "\n")
	for i, line := range lines {
		if args, ok := strings.CutPrefix(line, path+" "); ok {
			lines[i] = styled(out, command, path) + styled(out, argument, " "+args)
		} else if strings.HasPrefix(line, "# ") {
			lines[i] = styled(out, base, line)
		} else {
			lines[i] = styled(out, command, line)
		}
	}
	if !colorsEnabled(out) {
		return "  " + strings.ReplaceAll(strings.Join(lines, "\n"), "\n", "\n  ")
	}
	block := strings.Join(lines, "\n")
	if size, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ); err == nil && lipgloss.Width(block)+indent+6 > int(size.Col) {
		return base.MarginLeft(2).Render(block)
	}
	return base.MarginLeft(2).Padding(1, 2).Render(block)
}

type Row struct {
	Name, Description string
}

func Rows(title string, rows []Row) {
	if len(rows) == 0 {
		return
	}
	Say("")
	Heading(title)
	width := 0
	for _, row := range rows {
		width = max(width, lipgloss.Width(row.Name))
	}
	indent := width + 5
	size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	stack := err == nil && size.Col > 0 && int(size.Col)-indent < 24
	for _, row := range rows {
		if stack {
			Say("  " + row.Name)
			Say("    " + wrap(os.Stdout, row.Description, 4, false))
			continue
		}
		gap := strings.Repeat(" ", width-lipgloss.Width(row.Name)+3)
		Say("  " + row.Name + gap + wrap(os.Stdout, row.Description, indent, false))
	}
}

func Prose(message string) { Say(wrap(os.Stdout, message, 0, false)) }

func Indented(message string) { Say("  " + wrap(os.Stdout, message, 2, false)) }

// Put suggested commands and URLs on their own lines so they stay copyable.
func wrap(out *os.File, message string, indent int, commands bool) string {
	lines := strings.Split(message, "\n")
	size, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
	for i, line := range lines {
		if commands && strings.HasPrefix(strings.TrimSpace(line), "https://") {
			continue
		}
		if commands && (line == "stowaway" || strings.HasPrefix(line, "stowaway ")) {
			if i > 0 && lines[i-1] == "Example" {
				lines[i] = exampleBlock(out, "", line, indent)
				continue
			}
			lines[i] = "  " + styled(out, codeStyle, line)
			continue
		}
		if err != nil || int(size.Col) <= indent {
			continue
		}
		width := int(size.Col) - indent
		if lipgloss.Width(line) > width {
			wrapped := strings.Split(lipgloss.NewStyle().Width(width).Render(line), "\n")
			for j, part := range wrapped {
				wrapped[j] = strings.TrimRight(part, " ")
			}
			lines[i] = strings.Join(wrapped, "\n")
		}
	}
	return strings.ReplaceAll(strings.Join(lines, "\n"), "\n", "\n"+strings.Repeat(" ", indent))
}

func Hint(message string) {
	if message == "" {
		return
	}
	message = wrap(os.Stdout, message, 7, true)
	Say("  " + Bold("Tip  ") + message)
}

// Keep paths intact in pipes. In narrow terminals give the path its own
// line and align all continuations below it.
func PathField(label, path string) {
	path = ShortPath(path)
	prefix := "  " + label + ": "
	if size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ); err == nil && size.Col > 0 && lipgloss.Width(prefix+path) > int(size.Col) {
		Say("  " + label + ":")
		// Prefer a directory boundary over a hyphen inside a name.
		for width := int(size.Col) - 4; width > 0 && lipgloss.Width(path) > width; {
			part := ansi.Cut(path, 0, width)
			if end := strings.LastIndexByte(part, '/'); end > 0 {
				part = part[:end+1]
			}
			if part == "" || !strings.HasPrefix(path, part) {
				break
			}
			Say("    " + Code(part))
			path = path[len(part):]
		}
		Say("    " + Code(path))
		return
	}
	Say(prefix + Code(path))
}

func Field(label, value string) {
	Say(styled(os.Stdout, headingStyle, label+": ") + styled(os.Stdout, codeStyle, value))
}

// ErrorLine preserves literal paths and indentation in multi-line reports.
func ErrorLine(message string) { fmt.Fprintln(os.Stderr, message) }
func Problem(message string)   { ErrorLine(wrap(os.Stderr, message, 2, true)) }
func Warn(message string) {
	ErrorLine(styled(os.Stderr, warningStyle, wrap(os.Stderr, message, 2, true)))
}
func Fail(message string) {
	if terminal(os.Stderr) {
		message = styled(os.Stderr, failureStyle, "✗ ") + styled(os.Stderr, headingStyle, message)
	}
	Problem(message)
}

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

func (m GroupMarker) Symbol() string { return styled(os.Stdout, m.style, m.symbol) }

// Keep both ends of a link target visible. Pipes retain the full path.
func LinkTarget(line, target string) string {
	path := ShortPath(target)
	if size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ); err == nil {
		room := int(size.Col) - lipgloss.Width(line) - 3
		if width := lipgloss.Width(path); width > room && room > 4 {
			left := (room - 1) / 2
			head := ansi.Cut(path, 0, left)
			tail := ansi.Cut(path, width-(room-1-left), width)
			if i := strings.LastIndexByte(head, '/'); i >= 0 {
				head = head[:i+1]
			}
			if i := strings.IndexByte(tail, '/'); i >= 0 {
				tail = tail[i:]
			}
			path = head + "…" + tail
		}
	}
	return line + styled(os.Stdout, detailStyle, " → "+path)
}

func Group(title string, paths []string, marker GroupMarker) {
	writeGroup(os.Stdout, title, paths, marker)
}

func Failures(title string, problems []string) {
	writeGroup(os.Stderr, title, problems, failureMarker)
}

func writeGroup(out *os.File, title string, paths []string, marker GroupMarker) {
	if len(paths) == 0 {
		return
	}
	prefix, indent := "", "  "
	if terminal(out) {
		prefix = styled(out, marker.style, marker.symbol) + " "
		indent = "    "
	}
	header := prefix + styled(out, headingStyle, title) + " " + styled(out, detailStyle, fmt.Sprintf("(%d)", len(paths)))
	fmt.Fprintln(out, wrap(out, header, 2, false))
	for _, path := range paths {
		if out == os.Stderr {
			path = wrap(out, path, len(indent)+2, true)
		} else {
			path = wrap(out, Code(path), len(indent), false)
		}
		fmt.Fprintln(out, indent+path)
	}
}

// Arg formats the last positional argument in a shell command.
func Arg(value string) string {
	prefix := ""
	if strings.HasPrefix(value, "-") {
		prefix = "-- "
	}
	if strings.ContainsAny(value, "\n\r") {
		escaped := strings.NewReplacer("\\", "\\\\", "'", "\\'", "\n", "\\n", "\r", "\\r").Replace(value)
		return prefix + "$'" + escaped + "'"
	}
	if value == "" || strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._/-", r))
	}) >= 0 {
		value = "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
	}
	return prefix + value
}

func Heading(s string) { Prose(Bold(s)) }

func Result(title string, marker GroupMarker) {
	prefix := ""
	if terminal(os.Stdout) {
		prefix = styled(os.Stdout, marker.style, marker.symbol) + " "
	}
	Heading(prefix + title)
}
