package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeSource struct {
	payload []byte
	err     error
	called  bool
}

func (f *fakeSource) SaveImages(context.Context, []string) (io.ReadCloser, error) {
	f.called = true
	if f.err != nil {
		return nil, f.err
	}
	return io.NopCloser(bytes.NewReader(f.payload)), nil
}

func TestCreateWritesImagesAndProjectFiles(t *testing.T) {
	dir := t.TempDir()
	composeFile := filepath.Join(dir, "compose.yaml")
	writeFile(t, composeFile, "services: {}\n")
	envFile := filepath.Join(dir, "envs", "web.env")
	writeFile(t, envFile, "A=1\n")
	output := filepath.Join(dir, "bundle.tar")

	source := &fakeSource{payload: imageArchive(t, map[string]string{
		"manifest.json":   "[]",
		"blobs/layer.tar": "layer",
	})}

	spec := Spec{
		Images: []string{"nginx:latest"},
		Files:  []File{{Source: composeFile, Name: "compose.yaml"}, {Source: envFile, Name: "envs/web.env"}},
		Output: output,
	}
	if err := Create(context.Background(), source, spec); err != nil {
		t.Fatalf("Create: %v", err)
	}

	assertEntries(t, readArchive(t, output), map[string]string{
		"manifest.json":   "[]",
		"blobs/layer.tar": "layer",
		"compose.yaml":    "services: {}\n",
		"envs/web.env":    "A=1\n",
	})

	for _, name := range dirEntries(t, dir) {
		if strings.HasPrefix(name, ".pack-compose-") {
			t.Errorf("temporary file left behind: %s", name)
		}
	}
}

func TestCreateCompressesGzipOutput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "bundle.tar.gz")

	source := &fakeSource{payload: imageArchive(t, map[string]string{"manifest.json": "[]"})}
	spec := Spec{Images: []string{"nginx:latest"}, Output: output}
	if err := Create(context.Background(), source, spec); err != nil {
		t.Fatalf("Create: %v", err)
	}

	assertEntries(t, readArchive(t, output), map[string]string{"manifest.json": "[]"})
}

func TestCreateRequiresImages(t *testing.T) {
	err := Create(context.Background(), &fakeSource{}, Spec{Output: filepath.Join(t.TempDir(), "bundle.tar")})
	if err == nil {
		t.Fatal("expected an error when there is nothing to bundle")
	}
}

func TestCreateValidatesFilesBeforeSavingImages(t *testing.T) {
	dir := t.TempDir()
	source := &fakeSource{payload: imageArchive(t, map[string]string{"manifest.json": "[]"})}
	spec := Spec{
		Images: []string{"nginx:latest"},
		Files:  []File{{Source: filepath.Join(dir, "missing.env"), Name: "missing.env"}},
		Output: filepath.Join(dir, "bundle.tar"),
	}

	if err := Create(context.Background(), source, spec); err == nil {
		t.Fatal("expected an error for a missing project file")
	}
	if source.called {
		t.Error("image export must not start when project files are invalid")
	}
}

func TestCreateRejectsDuplicateArchiveNames(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.env")
	second := filepath.Join(dir, "second.env")
	writeFile(t, first, "A=1\n")
	writeFile(t, second, "B=2\n")

	source := &fakeSource{payload: imageArchive(t, map[string]string{"manifest.json": "[]"})}
	spec := Spec{
		Images: []string{"nginx:latest"},
		Files:  []File{{Source: first, Name: "same.env"}, {Source: second, Name: "same.env"}},
		Output: filepath.Join(dir, "bundle.tar"),
	}
	if err := Create(context.Background(), source, spec); err == nil {
		t.Fatal("expected duplicate archive names to be rejected")
	}
	if source.called {
		t.Error("image export must not start when archive names collide")
	}
}

func TestCreateLeavesNoPartialBundleOnFailure(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "bundle.tar")

	spec := Spec{Images: []string{"nginx:latest"}, Output: output}
	if err := Create(context.Background(), &fakeSource{err: errors.New("docker unreachable")}, spec); err == nil {
		t.Fatal("expected the underlying failure to surface")
	}

	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("bundle must not exist after a failure, stat error: %v", err)
	}
	if files := dirEntries(t, dir); len(files) != 0 {
		t.Errorf("temporary files must be cleaned up, got %v", files)
	}
}

func imageArchive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	for name, body := range entries {
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func readArchive(t *testing.T, path string) map[string]string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	var reader io.Reader = file
	if strings.HasSuffix(path, ".gz") {
		gzipReader, err := gzip.NewReader(file)
		if err != nil {
			t.Fatal(err)
		}
		defer gzipReader.Close()
		reader = gzipReader
	}

	entries := make(map[string]string)
	tarReader := tar.NewReader(reader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			return entries
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tarReader)
		if err != nil {
			t.Fatal(err)
		}
		entries[header.Name] = string(body)
	}
}

func assertEntries(t *testing.T, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("archive entries = %v, want %v", got, want)
	}
	for name, body := range want {
		if got[name] != body {
			t.Errorf("entry %q = %q, want %q", name, got[name], body)
		}
	}
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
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
