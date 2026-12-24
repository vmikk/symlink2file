package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

// Program version (can be set at build time with -ldflags "-X main.version=...")
var version = "1.5.0"

// Global flag variables
var (
	noBackup       bool
	brokenSymlinks string
	noRecurse      bool
	noFsync        bool
	verbose        bool
)

// Exit codes
const (
	exitProblems    = 1   // Some symlinks could not be replaced (errors or skipped symlinks)
	exitInterrupted = 130 // Interrupted by a signal
)

// Exit code set by the command
var exitCode int

// Help message
var customUsageTemplate = `%ssymlink2file%s - converts symbolic links to regular files

%sUsage:%s
  %ssymlink2file%s [directory] %s[flags]%s

%sOptions:%s
{{.LocalFlags.FlagUsages}}
%sExamples:%s
  # Convert all symlinks in current directory and subdirectories
  %ssymlink2file .%s

  # Convert symlinks in /path/to/dir, delete broken ones, no backups
  %ssymlink2file --broken-symlinks delete --no-backup /path/to/dir%s

  # Convert symlinks in current directory only (no subdirectories)
  %ssymlink2file --no-recurse .%s

%sMore information:%s
  %shttps://github.com/vmikk/symlink2file%s
`

// Root command definition
var rootCmd = &cobra.Command{
	Use:           "symlink2file [directory]",
	Short:         "",
	Long:          "",
	Version:       version,
	Args:          cobra.ExactArgs(1),
	SilenceErrors: true, // Errors are printed once, by main
	RunE:          run,
}

func run(cmd *cobra.Command, args []string) error {
	// Arguments and flags are valid at this point: further errors should not print the usage text
	cmd.SilenceUsage = true

	root, err := resolveRoot(args[0])
	if err != nil {
		return err
	}

	log := newLogger(verbose)
	opts := options{
		backup:       !noBackup,
		recurse:      !noRecurse,
		deleteBroken: brokenSymlinks == "delete",
		fsync:        !noFsync,
	}

	// Create context that can be cancelled by signals
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopSignals := handleSignals(cancel, log)
	defer stopSignals()

	// Process symlinks
	st := &stats{}
	start := time.Now()
	stopProgress := log.startProgress(st)
	err = newWalker(ctx, root, opts, st, log).run()
	stopProgress()

	if ctx.Err() != nil {
		log.Summary(st, time.Since(start), true)
		exitCode = exitInterrupted
		return nil
	}
	if err != nil {
		return fmt.Errorf("processing symlinks: %w", err)
	}

	log.Summary(st, time.Since(start), false)
	if st.failed() {
		exitCode = exitProblems
	}
	return nil
}

// handleSignals cancels the processing on SIGINT or SIGTERM (e.g., at the end of a SLURM job's time limit).
// The item being copied is cleaned up and the symlink is kept;
// a second signal terminates the program immediately.
func handleSignals(cancel context.CancelFunc, log *logger) (stop func()) {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-sigChan:
			signal.Stop(sigChan) // Restore the default handling, so that the next signal terminates the program
			log.Warnf("Received %v signal, stopping (send it again to terminate immediately)...", sig)
			cancel()
		case <-done:
		}
	}()
	return func() {
		signal.Stop(sigChan)
		close(done)
	}
}

func init() {
	// Define flags with both short and long versions
	rootCmd.Flags().BoolVarP(&noBackup, "no-backup", "b", false, "Skip creating backups of replaced symlinks")
	rootCmd.Flags().BoolVarP(&noRecurse, "no-recurse", "r", false, "Process only the specified directory, skip subdirectories")
	rootCmd.Flags().StringVarP(&brokenSymlinks, "broken-symlinks", "s", "keep", "Action for broken symlinks: 'keep' or 'delete'")
	rootCmd.Flags().BoolVar(&noFsync, "no-fsync", false, "Do not flush each copied file to disk (faster for many small files,\nbut a system crash shortly after the run may leave incomplete copies)")
	rootCmd.Flags().BoolVar(&verbose, "verbose", false, "Report every replaced symlink")

	// Disable automatic flag sorting
	rootCmd.Flags().SortFlags = false

	// Set custom usage template (with colors only on a terminal)
	c := func(color string) string {
		if stdoutColor {
			return color
		}
		return ""
	}
	tmpl := fmt.Sprintf(customUsageTemplate,
		c(blueColor), c(resetColor), // Title
		c(greenColor), c(resetColor), // Usage header
		c(blueColor), c(resetColor), // cmd
		c(greyColor), c(resetColor), // Flags
		c(greenColor), c(resetColor), // Options header
		c(greenColor), c(resetColor), // Examples header
		c(greyColor), c(resetColor), // example 1
		c(greyColor), c(resetColor), // example 2
		c(greyColor), c(resetColor), // example 3
		c(greenColor), c(resetColor), // More information header
		c(greyColor), c(resetColor), // URL link
	)
	rootCmd.SetUsageTemplate(tmpl)

	// Add flag completion for broken-symlinks
	rootCmd.RegisterFlagCompletionFunc("broken-symlinks", func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return []cobra.Completion{
			cobra.CompletionWithDesc("keep", "Keep broken symlinks as-is"),
			cobra.CompletionWithDesc("delete", "Delete broken symlinks"),
		}, cobra.ShellCompDirectiveDefault
	})

	// Validate broken-symlinks flag in PreRunE
	rootCmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if brokenSymlinks != "keep" && brokenSymlinks != "delete" {
			return fmt.Errorf("invalid value for --broken-symlinks: %s. Must be 'keep' or 'delete'", brokenSymlinks)
		}
		return nil
	}
}

// Main function - entry point using Cobra
func main() {
	if err := rootCmd.Execute(); err != nil {
		printError("Error: %v", err)
		os.Exit(1)
	}
	os.Exit(exitCode)
}
