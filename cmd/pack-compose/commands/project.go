package commands

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/pack-compose/pack-compose/pkg/compose"
	"github.com/pack-compose/pack-compose/pkg/image"
	"github.com/spf13/cobra"
)

// pullBuildableFlag lets pull and bundle opt into pulling images that are also
// built from a build section.
var pullBuildableFlag bool

// addPullFlags registers the image selection flags shared by pull and bundle.
func addPullFlags(cmd *cobra.Command) {
	cmd.Flags().StringSliceP("platform", "p", nil, "target platform, e.g. linux/amd64 (one platform per archive)")
	cmd.Flags().StringSliceP("image-arch", "i", nil, "target image architecture, e.g. amd64")
	cmd.Flags().BoolVar(&pullBuildableFlag, "pull-buildable", false, "also pull images of services that have a build section")
}

// loadProject resolves the compose project of the current directory.
func loadProject(ctx context.Context) (*compose.Project, error) {
	workDir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return compose.Resolve(ctx, compose.Options{WorkDir: workDir, File: composeFileFlag})
}

// requestedPlatforms returns the platforms selected on the command line.
// An empty result means the host platform.
func requestedPlatforms(cmd *cobra.Command) ([]string, error) {
	platforms, err := cmd.Flags().GetStringSlice("platform")
	if err != nil {
		return nil, err
	}
	arches, err := cmd.Flags().GetStringSlice("image-arch")
	if err != nil {
		return nil, err
	}
	return image.NormalizePlatforms(platforms, arches)
}

// pullImages pulls every image for every requested platform. It stops at the
// first failure because a bundle is useless without all of its images.
func pullImages(ctx context.Context, project *compose.Project, platforms []string, includeBuildable bool) error {
	images := pullableImages(project, includeBuildable)
	if len(images) == 0 {
		fmt.Println("No images to pull.")
		return nil
	}

	cli, err := image.NewClient()
	if err != nil {
		return err
	}
	defer cli.Close()

	credentials, err := image.LoadCredentials()
	if err != nil {
		return err
	}

	puller := image.NewPuller(cli)
	puller.Credentials = credentials
	if debugFlag {
		puller.Progress = os.Stdout
	}

	if len(platforms) == 0 {
		platforms = []string{""}
	}
	for _, ref := range images {
		for _, platform := range platforms {
			target := ref
			if platform != "" {
				target = fmt.Sprintf("%s (%s)", ref, platform)
			}
			fmt.Printf("Pulling %s ...\n", target)
			if err := pullWithRetry(ctx, puller, ref, platform); err != nil {
				return fmt.Errorf("pull %s: %w", target, err)
			}
		}
	}
	return nil
}

// pullableImages drops images that are expected to be built locally.
func pullableImages(project *compose.Project, includeBuildable bool) []string {
	if includeBuildable || len(project.BuildImages) == 0 {
		return project.Images
	}
	built := make(map[string]struct{}, len(project.BuildImages))
	for _, ref := range project.BuildImages {
		built[ref] = struct{}{}
	}

	pullable := make([]string, 0, len(project.Images))
	var skipped []string
	for _, ref := range project.Images {
		if _, ok := built[ref]; ok {
			skipped = append(skipped, ref)
			continue
		}
		pullable = append(pullable, ref)
	}
	fmt.Printf("Skipping %d image(s) with a build section (use --pull-buildable to include them): %s\n",
		len(skipped), strings.Join(skipped, ", "))
	return pullable
}

// pullWithRetry runs one pull, retrying once on transient failures.
func pullWithRetry(ctx context.Context, puller *image.Puller, ref, platform string) error {
	const attempts = 2
	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		attemptCtx := ctx
		var cancel context.CancelFunc
		if timeoutFlag > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, timeoutFlag)
		}
		err = puller.Pull(attemptCtx, ref, platform)
		if cancel != nil {
			cancel()
		}
		if err == nil {
			return nil
		}
		if ctx.Err() != nil || attempt == attempts {
			break
		}
		fmt.Printf("  retrying (%v)\n", err)
	}
	return err
}
