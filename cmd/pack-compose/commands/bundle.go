package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/docker/docker/client"
	"github.com/pack-compose/pack-compose/pkg/bundle"
	"github.com/pack-compose/pack-compose/pkg/compose"
	"github.com/pack-compose/pack-compose/pkg/image"
	"github.com/spf13/cobra"
)

var bundleCmd = &cobra.Command{
	Use:   "bundle",
	Short: "Bundle images and project files into one archive",
	Long:  `Parse the compose project, pull its images and write one archive that can be loaded on an offline host.`,
	RunE:  runBundle,
}

var (
	outputFlag         string
	includeComposeFlag bool
	skipPullFlag       bool
)

func init() {
	rootCmd.AddCommand(bundleCmd)
	addPullFlags(bundleCmd)
	bundleCmd.Flags().StringVarP(&outputFlag, "output", "o", "pack-compose-bundle.tar", "output archive path (.tar, .tar.gz or .tgz)")
	bundleCmd.Flags().BoolVar(&includeComposeFlag, "include-compose", true, "include compose and env files in the archive")
	bundleCmd.Flags().BoolVar(&skipPullFlag, "skip-pull", false, "use local images instead of pulling")
}

func runBundle(cmd *cobra.Command, _ []string) error {
	ctx := cmd.Context()

	project, err := loadProject(ctx)
	if err != nil {
		return err
	}
	if len(project.Images) == 0 {
		return fmt.Errorf("no images referenced by project %q", project.Name)
	}

	platforms, err := requestedPlatforms(cmd)
	if err != nil {
		return err
	}
	// `docker save` exports one platform per tag, so asking for several in a
	// single archive would silently drop all but the last one.
	if len(platforms) > 1 {
		return multiPlatformError(platforms)
	}

	if !skipPullFlag {
		if err := pullImages(ctx, project, platforms, pullBuildableFlag); err != nil {
			return err
		}
	}

	output, err := filepath.Abs(outputFlag)
	if err != nil {
		return err
	}
	for _, file := range project.Files {
		if output == file.Source {
			return fmt.Errorf("output %s would overwrite project file %s", output, file.Source)
		}
	}

	cli, err := image.NewClient()
	if err != nil {
		return err
	}
	defer cli.Close()

	if len(platforms) == 1 {
		if err := ensurePlatform(ctx, cli, project.Images, platforms[0]); err != nil {
			return err
		}
	}

	spec := bundle.Spec{Images: project.Images, Output: output, Progress: os.Stdout}
	if includeComposeFlag {
		for _, file := range project.Files {
			spec.Files = append(spec.Files, bundle.File{Source: file.Source, Name: file.Name})
		}
	}
	reportUnbundled(project, includeComposeFlag)

	fmt.Printf("Bundling %d image(s) into %s ...\n", len(spec.Images), output)
	if err := bundle.Create(ctx, image.NewSaver(cli), spec); err != nil {
		return err
	}
	fmt.Printf("Bundle created: %s\n", output)
	if bundle.CompressByExtension(output) {
		fmt.Printf("Load it on the target host with: gunzip -c %s | docker load\n", filepath.Base(output))
	}

	return nil
}

// multiPlatformError explains why one bundle cannot carry several platforms and
// shows the per-platform invocations instead.
func multiPlatformError(platforms []string) error {
	examples := make([]string, 0, 2)
	for i, platform := range platforms {
		if i == 2 {
			break
		}
		examples = append(examples, fmt.Sprintf("-i %s -o bundle-%s.tar", platform, strings.ReplaceAll(platform, "/", "-")))
	}
	return fmt.Errorf("docker save exports a single platform per archive, so %d platforms cannot share one bundle; write one bundle per platform:\n  %s",
		len(platforms), strings.Join(examples, "\n  "))
}

// ensurePlatform fails when the local image does not match the requested
// platform, which is what `--skip-pull` previously did silently.
func ensurePlatform(ctx context.Context, cli *client.Client, images []string, platform string) error {
	for _, ref := range images {
		actual, err := image.InspectPlatform(ctx, cli, ref)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", ref, err)
		}
		if !image.MatchesPlatform(platform, actual) {
			return fmt.Errorf("image %s is %s locally but %s was requested; pull it for that platform or drop --skip-pull", ref, actual, platform)
		}
	}
	return nil
}

// reportUnbundled tells the user what the archive does not contain.
func reportUnbundled(project *compose.Project, includeFiles bool) {
	if includeFiles {
		var external []string
		for _, file := range project.Files {
			if file.External {
				external = append(external, file.Source)
			}
		}
		if len(external) > 0 {
			fmt.Printf("Warning: %d file(s) live outside the project directory and are archived at the bundle root:\n", len(external))
			for _, path := range external {
				fmt.Printf("  %s\n", path)
			}
		}
	}
	if len(project.Mounts) > 0 {
		fmt.Printf("Warning: %d bind mount source(s) are runtime data and are not bundled:\n", len(project.Mounts))
		for i, path := range project.Mounts {
			if i == 5 {
				fmt.Printf("  ...\n")
				break
			}
			fmt.Printf("  %s\n", path)
		}
	}
}
