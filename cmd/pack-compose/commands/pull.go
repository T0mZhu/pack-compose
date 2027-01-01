package commands

import (
	"github.com/spf13/cobra"
)

var pullCmd = &cobra.Command{
	Use:   "pull",
	Short: "Pull all images from the compose project",
	Long:  `Parse the compose project of the current directory and pull all referenced images.`,
	RunE:  runPull,
}

func init() {
	rootCmd.AddCommand(pullCmd)
	addPullFlags(pullCmd)
}

func runPull(cmd *cobra.Command, _ []string) error {
	project, err := loadProject(cmd.Context())
	if err != nil {
		return err
	}
	platforms, err := requestedPlatforms(cmd)
	if err != nil {
		return err
	}
	return pullImages(cmd.Context(), project, platforms, pullBuildableFlag)
}
