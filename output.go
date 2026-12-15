package main

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/briandowns/spinner"
)

// Colors for the output
const (
	redColor    = "\033[31m"       // Red for errors
	greenColor  = "\033[38;5;150m" // Pastel green
	blueColor   = "\033[38;5;110m" // Pastel blue
	greyColor   = "\033[38;5;246m" // Soft gray for commands
	yellowColor = "\033[38;5;179m" // Pastel yellow for warnings
	resetColor  = "\033[0m"        // Reset to default color
)

// Interval between progress lines when stderr is not a terminal (e.g., in batch job logs)
var progressInterval = 60 * time.Second

// Whether to use colors on stdout and stderr (decided once at startup)
var (
	stdoutColor = colorEnabled(os.Stdout)
	stderrColor = colorEnabled(os.Stderr)
)

// Check if the output is a terminal
func isTerminal(f *os.File) bool {
	if stat, err := f.Stat(); err == nil {
		mode := stat.Mode()
		return (mode & os.ModeCharDevice) == os.ModeCharDevice
	}
	return false
}

// Use colors only on a terminal, and only if NO_COLOR is not set (https://no-color.org)
func colorEnabled(f *os.File) bool {
	return os.Getenv("NO_COLOR") == "" && isTerminal(f)
}

func colorize(enabled bool, color, msg string) string {
	if !enabled {
		return msg
	}
	return color + msg + resetColor
}

// Print an error message to stderr (for use outside of the logger, e.g., for fatal errors)
func printError(format string, a ...any) {
	fmt.Fprintln(os.Stderr, colorize(stderrColor, redColor, fmt.Sprintf(format, a...)))
}

// logger serializes all output, so that messages do not interleave with the spinner.
// Actions and the summary go to stdout; warnings, errors and progress go to stderr.
type logger struct {
	mu      sync.Mutex
	verbose bool
	spin    *spinner.Spinner // set while the spinner is running
}

func newLogger(verbose bool) *logger {
	return &logger{verbose: verbose}
}

func (l *logger) write(f *os.File, useColor bool, color, format string, a ...any) {
	msg := colorize(useColor, color, fmt.Sprintf(format, a...))

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.spin != nil {
		// Hold the spinner while printing and clear its line; it redraws itself below the message
		l.spin.Lock()
		defer l.spin.Unlock()
		fmt.Fprint(os.Stderr, "\r\033[K")
	}
	fmt.Fprintln(f, msg)
}

// Infof reports an action (stdout)
func (l *logger) Infof(format string, a ...any) {
	l.write(os.Stdout, stdoutColor, blueColor, format, a...)
}

// Removalf reports a deletion (stdout)
func (l *logger) Removalf(format string, a ...any) {
	l.write(os.Stdout, stdoutColor, redColor, format, a...)
}

// Verbosef reports per-symlink details, only with --verbose (stdout)
func (l *logger) Verbosef(format string, a ...any) {
	if l.verbose {
		l.write(os.Stdout, stdoutColor, greyColor, format, a...)
	}
}

// Warnf reports something that was left unchanged (stderr)
func (l *logger) Warnf(format string, a ...any) {
	l.write(os.Stderr, stderrColor, yellowColor, format, a...)
}

// Errorf reports a failure (stderr)
func (l *logger) Errorf(format string, a ...any) {
	l.write(os.Stderr, stderrColor, redColor, format, a...)
}

// startProgress shows progress until the returned function is called:
// a spinner with live counts on a terminal, or a progress line every progressInterval otherwise (e.g., in batch jobs)
func (l *logger) startProgress(st *stats) (stop func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup

	if isTerminal(os.Stderr) {
		if l.verbose {
			return func() {} // per-symlink messages show the progress
		}
		s := spinner.New(spinner.CharSets[11], 100*time.Millisecond, spinner.WithWriter(os.Stderr))
		s.Suffix = " Processing symlinks..."
		if stderrColor {
			s.Color("green")
		}
		l.mu.Lock()
		l.spin = s
		l.mu.Unlock()
		s.Start()

		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					s.Lock()
					s.Suffix = " Processing symlinks: " + st.progress()
					s.Unlock()
				}
			}
		}()

		return func() {
			close(done)
			wg.Wait()
			l.mu.Lock()
			defer l.mu.Unlock()
			s.Stop()
			l.spin = nil
		}
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(progressInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				l.write(os.Stderr, false, "", "Progress: %s", st.progress())
			}
		}
	}()
	return func() {
		close(done)
		wg.Wait()
	}
}

// Summary prints the final statistics (stdout)
func (l *logger) Summary(st *stats, elapsed time.Duration, interrupted bool) {
	switch {
	case interrupted:
		l.write(os.Stdout, stdoutColor, blueColor, "Operation cancelled after %s: %s", formatDuration(elapsed), st.summary())
	case st.failed():
		l.write(os.Stdout, stdoutColor, redColor, "Symlink replacement finished with problems in %s: %s", formatDuration(elapsed), st.summary())
	default:
		l.write(os.Stdout, stdoutColor, greenColor, "Symlink replacement complete in %s: %s", formatDuration(elapsed), st.summary())
	}
}

// stats counts the outcomes of processing symlinks (safe for concurrent use)
type stats struct {
	files         atomic.Int64 // symlinks to files replaced
	dirs          atomic.Int64 // symlinks to directories replaced
	bytes         atomic.Int64 // data copied
	brokenKept    atomic.Int64
	brokenDeleted atomic.Int64
	skipped       atomic.Int64 // symlinks left in place on purpose (unsupported target type, cycle)
	errors        atomic.Int64 // symlinks that could not be processed
}

// failed reports whether some symlinks could not be replaced (determines the exit code)
func (s *stats) failed() bool {
	return s.skipped.Load() > 0 || s.errors.Load() > 0
}

func (s *stats) progress() string {
	return fmt.Sprintf("replaced %s, %s (%s copied)",
		count(s.files.Load(), "file", "files"), count(s.dirs.Load(), "directory", "directories"),
		humanBytes(s.bytes.Load()))
}

func (s *stats) summary() string {
	return fmt.Sprintf("%s; broken symlinks: %d kept, %d deleted; %d skipped; %s",
		s.progress(), s.brokenKept.Load(), s.brokenDeleted.Load(), s.skipped.Load(),
		count(s.errors.Load(), "error", "errors"))
}

// count formats a number with the singular or plural form of a noun
func count(n int64, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

// humanBytes formats a size with binary units (e.g., 1.5 GiB)
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return d.Round(time.Microsecond).String()
	case d < time.Second:
		return d.Round(time.Millisecond).String()
	default:
		return d.Round(100 * time.Millisecond).String()
	}
}
