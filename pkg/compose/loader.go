package compose

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	composecli "github.com/compose-spec/compose-go/v2/cli"
	"github.com/compose-spec/compose-go/v2/types"
)

// Options controls how a compose project is located.
type Options struct {
	// WorkDir is the directory the command was started in.
	WorkDir string
	// File is an optional explicit compose file, absolute or relative to WorkDir.
	File string
}

// File is a project file that must travel with the images, e.g. a compose
// file, .env or a service env_file.
type File struct {
	// Source is the absolute path on this host.
	Source string
	// Name is the slash-separated path inside the bundle, relative to the
	// project directory when possible.
	Name string
	// External marks files outside the project directory; their original
	// relative location cannot be reproduced inside the bundle.
	External bool
}

// Project is the resolved input of a pack-compose run: what to fetch (images)
// and what must travel with it (project files).
type Project struct {
	Name string
	// ServiceCount counts services active without profiles.
	ServiceCount int
	// ProfileServiceCount counts services that only start with a profile;
	// their images are still bundled so the archive can run every profile.
	ProfileServiceCount int
	// Images are the image references referenced by all services, de-duplicated.
	Images []string
	// BuildImages are the images whose service also has a build section; they
	// are usually built locally and may not exist in a registry.
	BuildImages []string
	// WithoutImage lists services that only have a build section, so there is
	// no image to export.
	WithoutImage []string
	// Files must be shipped with the images for `docker compose up` to work.
	Files []File
	// Mounts lists bind mount sources; they are referenced by the project but
	// deliberately not bundled as they are runtime data.
	Mounts []string
}

// Resolve loads the compose project and extracts everything pack-compose needs.
// Relative paths inside the compose file resolve against the compose file
// directory, matching `docker compose` behaviour.
func Resolve(ctx context.Context, opts Options) (*Project, error) {
	workDir := opts.WorkDir
	if workDir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		workDir = wd
	}
	workDir, err := filepath.Abs(workDir)
	if err != nil {
		return nil, err
	}

	configPaths, projectDir, err := resolveConfigPaths(workDir, opts.File)
	if err != nil {
		return nil, err
	}

	options, err := composecli.NewProjectOptions(configPaths,
		composecli.WithWorkingDirectory(projectDir),
		composecli.WithOsEnv,
		composecli.WithEnvFiles(),
		composecli.WithDotEnv,
	)
	if err != nil {
		return nil, err
	}

	loaded, err := composecli.ProjectFromOptions(ctx, options)
	if err != nil {
		return nil, err
	}

	images, withoutImage, buildImages := collectImages(loaded)
	files, mounts := collectFiles(loaded, projectDir)
	return &Project{
		Name:                loaded.Name,
		ServiceCount:        len(loaded.Services),
		ProfileServiceCount: len(loaded.DisabledServices),
		Images:              images,
		BuildImages:         buildImages,
		WithoutImage:        withoutImage,
		Files:               files,
		Mounts:              mounts,
	}, nil
}

// resolveConfigPaths finds the compose file(s) to load and the project
// directory they belong to. The project directory is always the directory of
// the first compose file, so `.env` and relative paths resolve the same way as
// `docker compose`, even when started from a subdirectory.
func resolveConfigPaths(workDir, file string) ([]string, string, error) {
	if file != "" {
		path, err := absolutePath(workDir, file)
		if err != nil {
			return nil, "", err
		}
		if _, err := os.Stat(path); err != nil {
			return nil, "", fmt.Errorf("compose file: %w", err)
		}
		return []string{path}, filepath.Dir(path), nil
	}

	discovery, err := composecli.NewProjectOptions(nil,
		composecli.WithWorkingDirectory(workDir),
		composecli.WithDefaultConfigPath,
	)
	if err != nil {
		return nil, "", err
	}
	if len(discovery.ConfigPaths) == 0 {
		return nil, "", fmt.Errorf("no compose file found in %s", workDir)
	}
	return discovery.ConfigPaths, filepath.Dir(discovery.ConfigPaths[0]), nil
}

func absolutePath(workDir, path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(workDir, path)
	}
	return filepath.Abs(path)
}

func collectImages(project *types.Project) (images []string, withoutImage []string, buildImages []string) {
	seen := make(map[string]struct{}, len(project.Services)+len(project.DisabledServices))
	built := make(map[string]struct{})
	collect := func(services types.Services) {
		for _, name := range serviceNames(services) {
			service := services[name]
			if service.Image == "" {
				withoutImage = append(withoutImage, name)
				continue
			}
			if service.Build != nil {
				built[service.Image] = struct{}{}
			}
			if _, ok := seen[service.Image]; ok {
				continue
			}
			seen[service.Image] = struct{}{}
			images = append(images, service.Image)
		}
	}
	collect(project.Services)
	collect(project.DisabledServices)

	for _, ref := range images {
		if _, ok := built[ref]; ok {
			buildImages = append(buildImages, ref)
		}
	}
	return images, withoutImage, buildImages
}

func serviceNames(services types.Services) []string {
	return slices.Sorted(maps.Keys(services))
}

// collectFiles gathers everything the offline host needs besides the images:
// the compose files (including include/extends targets), .env and service level
// env_file/config/secret files. Bind mounts are reported separately.
func collectFiles(project *types.Project, projectDir string) ([]File, []string) {
	collector := newFileCollector(projectDir)
	for _, path := range project.ComposeFiles {
		collector.addComposeFile(path)
	}

	if envFile := filepath.Join(projectDir, ".env"); !envFileDisabled() && isRegularFile(envFile) {
		collector.add(envFile)
	}

	all := make(types.Services, len(project.Services)+len(project.DisabledServices))
	for name, service := range project.Services {
		all[name] = service
	}
	for name, service := range project.DisabledServices {
		all[name] = service
	}

	var mounts []string
	for _, name := range serviceNames(all) {
		service := all[name]
		for _, envFile := range service.EnvFiles {
			if isRegularFile(envFile.Path) {
				collector.add(envFile.Path)
			}
		}
		for _, volume := range service.Volumes {
			if volume.Type == "bind" && volume.Source != "" && !slices.Contains(mounts, volume.Source) {
				mounts = append(mounts, volume.Source)
			}
		}
	}

	for _, name := range slices.Sorted(maps.Keys(project.Configs)) {
		if file := project.Configs[name].File; file != "" && isRegularFile(file) {
			collector.add(file)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(project.Secrets)) {
		if file := project.Secrets[name].File; file != "" && isRegularFile(file) {
			collector.add(file)
		}
	}

	return collector.files, mounts
}

type fileCollector struct {
	projectDir string
	seen       map[string]struct{}
	compose    map[string]struct{}
	names      map[string]struct{}
	files      []File
}

func newFileCollector(projectDir string) *fileCollector {
	return &fileCollector{
		projectDir: projectDir,
		seen:       make(map[string]struct{}),
		compose:    make(map[string]struct{}),
		names:      make(map[string]struct{}),
	}
}

func (c *fileCollector) add(path string) {
	if path == "" {
		return
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return
	}
	if _, ok := c.seen[absolute]; ok {
		return
	}
	c.seen[absolute] = struct{}{}

	name, external := archiveName(c.projectDir, absolute)
	if _, ok := c.names[name]; ok {
		return
	}
	c.names[name] = struct{}{}
	c.files = append(c.files, File{Source: absolute, Name: name, External: external})
}

// addComposeFile adds a compose file and everything it references.
func (c *fileCollector) addComposeFile(path string) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return
	}
	if _, ok := c.compose[absolute]; ok {
		return
	}
	c.compose[absolute] = struct{}{}
	c.add(absolute)

	refs := collectReferences(absolute)
	for _, referenced := range refs.composeFiles {
		c.addComposeFile(referenced)
	}
	for _, referenced := range refs.plainFiles {
		if isRegularFile(referenced) {
			c.add(referenced)
		}
	}
}

func archiveName(projectDir, path string) (string, bool) {
	rel, err := filepath.Rel(projectDir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Base(path), true
	}
	return filepath.ToSlash(rel), false
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// envFileDisabled reports COMPOSE_DISABLE_ENV_FILE, which makes compose ignore
// the default .env; the file must then not be shipped either.
func envFileDisabled() bool {
	value, ok := os.LookupEnv("COMPOSE_DISABLE_ENV_FILE")
	if !ok {
		return false
	}
	disabled, err := strconv.ParseBool(value)
	return err == nil && disabled
}
