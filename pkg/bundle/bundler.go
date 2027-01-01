package bundle

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ImageSource streams a `docker save` archive for the given images.
type ImageSource interface {
	SaveImages(ctx context.Context, images []string) (io.ReadCloser, error)
}

// File is an extra file archived next to the images.
type File struct {
	// Source is the path on this host.
	Source string
	// Name is the slash-separated path inside the archive.
	Name string
}

// Spec describes the offline archive to create.
type Spec struct {
	// Images are exported from the local Docker daemon.
	Images []string
	// Files are added after the images, typically the compose project files.
	Files []File
	// Output is the archive path; its extension decides gzip compression.
	Output string
	// Progress receives coarse write progress; nil disables it.
	Progress io.Writer
}

// CompressByExtension reports whether the output path asks for gzip.
func CompressByExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".gz", ".tgz":
		return true
	}
	return false
}

// Create writes one archive containing the images followed by the project files
// at their project-relative paths, so `docker load` can read it directly and
// `docker compose up` works after extraction.
//
// The archive is assembled in a temporary file next to Output and moved into
// place only once complete, so a failed run never leaves a partial bundle.
func Create(ctx context.Context, source ImageSource, spec Spec) (err error) {
	if len(spec.Images) == 0 {
		return errors.New("nothing to bundle: no images")
	}
	if spec.Output == "" {
		return errors.New("nothing to bundle: no output path")
	}
	// Validate the project files before the potentially huge image export.
	if err := validateFiles(spec.Files); err != nil {
		return err
	}

	temp, err := os.CreateTemp(filepath.Dir(spec.Output), ".pack-compose-*.tmp")
	if err != nil {
		return fmt.Errorf("create bundle: %w", err)
	}
	defer func() {
		if err != nil {
			temp.Close()
			os.Remove(temp.Name())
		}
	}()

	if err = writeArchive(ctx, temp, source, spec); err != nil {
		return err
	}
	// Persist before rename so a crash cannot leave a zero-length bundle behind.
	if err = temp.Sync(); err != nil {
		return fmt.Errorf("sync bundle: %w", err)
	}
	if err = os.Chmod(temp.Name(), 0o644); err != nil {
		return fmt.Errorf("chmod bundle: %w", err)
	}
	if err = temp.Close(); err != nil {
		return fmt.Errorf("close bundle: %w", err)
	}
	if err = os.Rename(temp.Name(), spec.Output); err != nil {
		return fmt.Errorf("move bundle into place: %w", err)
	}
	return nil
}

func validateFiles(files []File) error {
	names := make(map[string]struct{}, len(files))
	for _, file := range files {
		name := path.Clean(file.Name)
		if name == "." || strings.HasPrefix(name, "..") || strings.HasPrefix(name, "/") {
			return fmt.Errorf("invalid archive name %q for %s", file.Name, file.Source)
		}
		if _, ok := names[name]; ok {
			return fmt.Errorf("duplicate archive entry %q", file.Name)
		}
		names[name] = struct{}{}

		handle, err := os.Open(file.Source)
		if err != nil {
			return fmt.Errorf("add %s: %w", file.Source, err)
		}
		info, err := handle.Stat()
		handle.Close()
		if err != nil {
			return fmt.Errorf("add %s: %w", file.Source, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("add %s: not a regular file", file.Source)
		}
	}
	return nil
}

func writeArchive(ctx context.Context, out io.Writer, source ImageSource, spec Spec) error {
	writer := out
	if spec.Progress != nil {
		writer = &progressWriter{writer: writer, progress: spec.Progress, next: progressStep}
	}
	var compressed *gzip.Writer
	if CompressByExtension(spec.Output) {
		compressed = gzip.NewWriter(writer)
		writer = compressed
	}

	archive := tar.NewWriter(writer)
	err := pack(ctx, archive, source, spec)
	if closeErr := archive.Close(); err == nil {
		err = closeErr
	}
	if compressed != nil {
		if closeErr := compressed.Close(); err == nil {
			err = closeErr
		}
	}
	return err
}

func pack(ctx context.Context, archive *tar.Writer, source ImageSource, spec Spec) error {
	stream, err := source.SaveImages(ctx, spec.Images)
	if err != nil {
		return err
	}
	defer stream.Close()

	if err := appendArchive(archive, stream); err != nil {
		return err
	}
	for _, file := range spec.Files {
		if err := appendFile(archive, file); err != nil {
			return err
		}
	}
	return nil
}

// appendArchive copies every entry of the image archive into the bundle,
// preserving names and sizes so the result stays `docker load` compatible.
func appendArchive(dst *tar.Writer, src io.Reader) error {
	reader := tar.NewReader(src)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read image archive: %w", err)
		}
		if err := dst.WriteHeader(header); err != nil {
			return fmt.Errorf("write image archive: %w", err)
		}
		if _, err := io.CopyN(dst, reader, header.Size); err != nil {
			return fmt.Errorf("write image archive: %w", err)
		}
	}
}

func appendFile(archive *tar.Writer, file File) error {
	handle, err := os.Open(file.Source)
	if err != nil {
		return fmt.Errorf("add %s: %w", file.Source, err)
	}
	defer handle.Close()

	info, err := handle.Stat()
	if err != nil {
		return fmt.Errorf("add %s: %w", file.Source, err)
	}

	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return fmt.Errorf("add %s: %w", file.Source, err)
	}
	header.Name = filepath.ToSlash(file.Name)
	if err := archive.WriteHeader(header); err != nil {
		return fmt.Errorf("add %s: %w", file.Source, err)
	}
	if _, err := io.Copy(archive, handle); err != nil {
		return fmt.Errorf("add %s: %w", file.Source, err)
	}
	return nil
}

const progressStep = 256 << 20

// progressWriter reports how many bytes reached the archive, so a multi-gigabyte
// docker save no longer looks like a hang.
type progressWriter struct {
	writer   io.Writer
	progress io.Writer
	written  int64
	next     int64
}

func (p *progressWriter) Write(data []byte) (int, error) {
	written, err := p.writer.Write(data)
	p.written += int64(written)
	if p.written >= p.next {
		fmt.Fprintf(p.progress, "  %d MiB written\n", p.written>>20)
		p.next = p.written + progressStep
	}
	return written, err
}
