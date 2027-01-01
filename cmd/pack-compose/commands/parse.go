package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

var parseCmd = &cobra.Command{
	Use:   "parse",
	Short: "List the images and files that would be bundled",
	Long:  `Parse the compose project of the current directory and list the images and files pack-compose would bundle.`,
	RunE:  runParse,
}

func init() {
	rootCmd.AddCommand(parseCmd)
}

func runParse(cmd *cobra.Command, _ []string) error {
	project, err := loadProject(cmd.Context())
	if err != nil {
		return err
	}

	fmt.Printf("Project: %s\n", project.Name)
	if project.ProfileServiceCount > 0 {
		fmt.Printf("Services: %d (+%d behind profiles)\n", project.ServiceCount, project.ProfileServiceCount)
	} else {
		fmt.Printf("Services: %d\n", project.ServiceCount)
	}
	if len(project.WithoutImage) > 0 {
		fmt.Printf("Services without image (skipped): %s\n", strings.Join(project.WithoutImage, ", "))
	}

	fmt.Printf("Images: %d\n", len(project.Images))
	for i, ref := range project.Images {
		fmt.Printf("  %d. %s\n", i+1, ref)
	}

	fmt.Printf("Files: %d\n", len(project.Files))
	for _, file := range project.Files {
		suffix := ""
		if file.External {
			suffix = "  (outside the project directory)"
		}
		fmt.Printf("  %s -> %s%s\n", file.Name, file.Source, suffix)
	}

	return nil
}
