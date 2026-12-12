package main

import (
	"fmt"
	"os"
	"time"

	"github.com/briandowns/spinner"
)

// Colors for the verbose output
const (
	redColor   = "\033[31m"       // Red for errors
	greenColor = "\033[38;5;150m" // Pastel green
	blueColor  = "\033[38;5;110m" // Pastel blue
	greyColor  = "\033[38;5;246m" // Soft gray for commands
	resetColor = "\033[0m"        // Reset to default color
)

// Check if the output is a terminal
func isTerminal(f *os.File) bool {
	if stat, err := f.Stat(); err == nil {
		mode := stat.Mode()
		return (mode & os.ModeCharDevice) == os.ModeCharDevice
	}
	return false
}

// Print with color (if the output is a terminal)
func coloredPrintf(color string, format string, a ...interface{}) {
	// Only use colors if stdout is a terminal
	if isTerminal(os.Stdout) {
		fmt.Printf(color+format+resetColor, a...)
	} else {
		fmt.Printf(format, a...)
	}
}

func startWorkingSpinner() func() {
	if !isTerminal(os.Stderr) {
		return func() {}
	}

	s := spinner.New(spinner.CharSets[11], 100*time.Millisecond, spinner.WithWriter(os.Stderr))
	s.Suffix = " Processing symlinks..."
	s.Color("green")
	s.Start()

	stopped := false
	return func() {
		if stopped {
			return
		}
		s.Stop()
		stopped = true
	}
}
