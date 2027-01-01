package commands

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

var (
	composeFileFlag string
	debugFlag       bool
	timeoutFlag     time.Duration
)

var rootCmd = &cobra.Command{
	Use:   "pack-compose",
	Short: "Bundle Docker Compose services for offline use",
	Long:  `pack-compose parses a Docker Compose project, pulls its images and writes a single archive that can be loaded on an offline host.`,
	// Errors are reported once, by main.
	SilenceErrors: true,
	// Flag parsing errors still show usage; runtime errors stay quiet because
	// the command silences usage right before running (see PersistentPreRun).
}

// Execute runs the CLI; in-flight work is cancelled on interrupt or SIGTERM.
func Execute() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return rootCmd.ExecuteContext(ctx)
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&composeFileFlag, "file", "f", "", "path to the compose file (default: search the working directory)")
	rootCmd.PersistentFlags().BoolVarP(&debugFlag, "debug", "d", false, "stream Docker pull progress")
	rootCmd.PersistentFlags().DurationVar(&timeoutFlag, "timeout", 30*time.Minute, "timeout per image pull (0 disables)")

	rootCmd.PersistentPreRun = func(cmd *cobra.Command, _ []string) {
		cmd.SilenceUsage = true
	}
}
