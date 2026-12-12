package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"
)

const (
	version = "1.3.0" // Program version
)

// Global flag variables
var (
	noBackup       bool
	brokenSymlinks string
	noRecurse      bool
)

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
	Use:     "symlink2file [directory]",
	Short:   "",
	Long:    "",
	Version: version,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Convert to absolute path
		targetDir, err := filepath.Abs(args[0])
		if err != nil {
			return fmt.Errorf("error resolving path: %w", err)
		}

		// Create context that can be cancelled by signals
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		// Handle signals for graceful shutdown
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		go func() {
			<-sigChan
			coloredPrintf(blueColor, "\nReceived interrupt signal, stopping...\n")
			cancel()
		}()

		// Process symlinks
		processedSymlinks := make(map[string]bool)
		stopSpinner := startWorkingSpinner()
		defer stopSpinner()
		if err := processSymlinks(ctx, targetDir, &noBackup, &noRecurse, brokenSymlinks, processedSymlinks); err != nil {
			stopSpinner()
			if ctx.Err() != nil {
				coloredPrintf(blueColor, "Operation cancelled.\n")
				os.Exit(130) // Exit code for interrupted by signal
			}
			return fmt.Errorf("processing symlinks: %w", err)
		}
		stopSpinner()

		// Count the number of processed symlinks
		count := 0
		for _, processed := range processedSymlinks {
			if processed {
				count++
			}
		}

		coloredPrintf(greenColor, "Symlink replacement complete. Processed %d symlinks.\n", count)
		return nil
	},
}

func init() {
	// Define flags with both short and long versions
	rootCmd.Flags().BoolVarP(&noBackup, "no-backup", "b", false, "Skip creating backups of replaced symlinks")
	rootCmd.Flags().BoolVarP(&noRecurse, "no-recurse", "r", false, "Process only the specified directory, skip subdirectories")
	rootCmd.Flags().StringVarP(&brokenSymlinks, "broken-symlinks", "s", "keep", "Action for broken symlinks: 'keep' or 'delete'")

	// Disable automatic flag sorting
	rootCmd.Flags().SortFlags = false

	// Set custom usage template with colors
	tmpl := fmt.Sprintf(customUsageTemplate,
		blueColor, resetColor, // Title
		greenColor, resetColor, // Usage header
		blueColor, resetColor, // cmd
		greyColor, resetColor, // Flags
		greenColor, resetColor, // Options header
		greenColor, resetColor, // Examples header
		greyColor, resetColor, // example 1
		greyColor, resetColor, // example 2
		greyColor, resetColor, // example 3
		greenColor, resetColor, // More information header
		greyColor, resetColor, // URL link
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
		coloredPrintf(redColor, "Error: %v\n", err)
		os.Exit(1)
	}
}
