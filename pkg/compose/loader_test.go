package compose

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestResolveUsesComposeFileDirectoryAsProjectDir(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "stack")
	writeFile(t, filepath.Join(projectDir, ".env"), "TAG=1.25.0\n")
	writeFile(t, filepath.Join(projectDir, "compose.yaml"), `services:
  web:
    image: nginx:${TAG}
  worker:
    image: nginx:${TAG}
  builder:
    build: .
`)

	project, err := Resolve(context.Background(), Options{WorkDir: root, File: "stack/compose.yaml"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if want := []string{"nginx:1.25.0"}; !slices.Equal(project.Images, want) {
		t.Errorf("images = %v, want %v", project.Images, want)
	}
	if want := []string{"builder"}; !slices.Equal(project.WithoutImage, want) {
		t.Errorf("services without image = %v, want %v", project.WithoutImage, want)
	}
	if project.ServiceCount != 3 {
		t.Errorf("service count = %d, want 3", project.ServiceCount)
	}

	wantFiles := []File{
		{Source: filepath.Join(projectDir, "compose.yaml"), Name: "compose.yaml"},
		{Source: filepath.Join(projectDir, ".env"), Name: ".env"},
	}
	if !slices.Equal(project.Files, wantFiles) {
		t.Errorf("files = %v, want %v", project.Files, wantFiles)
	}
}

func TestResolveFindsComposeFileInWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), `services:
  cache:
    image: redis:7
`)

	project, err := Resolve(context.Background(), Options{WorkDir: dir})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if want := []string{"redis:7"}; !slices.Equal(project.Images, want) {
		t.Errorf("images = %v, want %v", project.Images, want)
	}
	if want := []File{{Source: filepath.Join(dir, "docker-compose.yml"), Name: "docker-compose.yml"}}; !slices.Equal(project.Files, want) {
		t.Errorf("files = %v, want %v", project.Files, want)
	}
}

func TestResolveFromSubdirectoryUsesComposeFileDirectory(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, ".env"), "TAG=1.27\n")
	writeFile(t, filepath.Join(root, "compose.yaml"), `services:
  web:
    image: nginx:${TAG:-latest}
`)

	project, err := Resolve(context.Background(), Options{WorkDir: sub})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if want := []string{"nginx:1.27"}; !slices.Equal(project.Images, want) {
		t.Errorf("images = %v, want %v", project.Images, want)
	}
	wantFiles := []File{
		{Source: filepath.Join(root, "compose.yaml"), Name: "compose.yaml"},
		{Source: filepath.Join(root, ".env"), Name: ".env"},
	}
	if !slices.Equal(project.Files, wantFiles) {
		t.Errorf("files = %v, want %v", project.Files, wantFiles)
	}
}

func TestResolveIncludesProfileServices(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "compose.yaml"), `services:
  web:
    image: nginx:1
  extra:
    image: redis:7
    profiles: [extra]
`)

	project, err := Resolve(context.Background(), Options{WorkDir: dir})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if want := []string{"nginx:1", "redis:7"}; !slices.Equal(project.Images, want) {
		t.Errorf("images = %v, want %v (profile service image must be bundled)", project.Images, want)
	}
	if project.ServiceCount != 1 || project.ProfileServiceCount != 1 {
		t.Errorf("services = %d (+%d), want 1 (+1)", project.ServiceCount, project.ProfileServiceCount)
	}
}

func TestResolveCollectsReferencedFiles(t *testing.T) {
	root := t.TempDir()
	shared := filepath.Join(root, "shared")
	app := filepath.Join(root, "app")
	writeFile(t, filepath.Join(shared, "base.yaml"), `services:
  base:
    image: base:1
`)
	writeFile(t, filepath.Join(shared, "extends.yaml"), `services:
  derived:
    image: derived:1
`)
	writeFile(t, filepath.Join(app, "envs", "web.env"), "A=1\n")
	writeFile(t, filepath.Join(app, "cfg.txt"), "cfg\n")
	writeFile(t, filepath.Join(app, "compose.yaml"), `include:
  - ../shared/base.yaml
services:
  web:
    image: nginx:1
    env_file: ./envs/web.env
    configs:
      - source: cfg
        target: /etc/cfg.txt
    volumes:
      - ./data:/data
  other:
    extends:
      file: ../shared/extends.yaml
      service: derived
configs:
  cfg:
    file: ./cfg.txt
`)

	project, err := Resolve(context.Background(), Options{WorkDir: app})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	want := []File{
		{Source: filepath.Join(app, "compose.yaml"), Name: "compose.yaml"},
		{Source: filepath.Join(shared, "base.yaml"), Name: "base.yaml", External: true},
		{Source: filepath.Join(shared, "extends.yaml"), Name: "extends.yaml", External: true},
		{Source: filepath.Join(app, "envs", "web.env"), Name: "envs/web.env"},
		{Source: filepath.Join(app, "cfg.txt"), Name: "cfg.txt"},
	}
	if !slices.Equal(project.Files, want) {
		t.Errorf("files = %v\nwant %v", project.Files, want)
	}

	if wantMount := filepath.Join(app, "data"); !slices.Contains(project.Mounts, wantMount) {
		t.Errorf("mounts = %v, want it to contain %v", project.Mounts, wantMount)
	}
}

func TestResolveMarksImagesWithBuildSection(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "compose.yaml"), `services:
  app:
    image: app:local
    build: .
  web:
    image: nginx:1
`)

	project, err := Resolve(context.Background(), Options{WorkDir: dir})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if want := []string{"app:local"}; !slices.Equal(project.BuildImages, want) {
		t.Errorf("build images = %v, want %v", project.BuildImages, want)
	}
	if want := []string{"app:local", "nginx:1"}; !slices.Equal(project.Images, want) {
		t.Errorf("images = %v, want %v", project.Images, want)
	}
}

func TestResolveSkipsEnvFileWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "compose.yaml"), "services:\n  web:\n    image: nginx:1\n")
	writeFile(t, filepath.Join(dir, ".env"), "TAG=1\n")
	t.Setenv("COMPOSE_DISABLE_ENV_FILE", "true")

	project, err := Resolve(context.Background(), Options{WorkDir: dir})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	for _, file := range project.Files {
		if file.Name == ".env" {
			t.Errorf("disabled env file must not be shipped: %v", project.Files)
		}
	}
}

func TestResolveRejectsMissingComposeFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := Resolve(context.Background(), Options{WorkDir: dir, File: "missing.yaml"}); err == nil {
		t.Fatal("expected an error for a missing compose file")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
