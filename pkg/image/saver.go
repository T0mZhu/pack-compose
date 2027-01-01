package image

import (
	"context"
	"fmt"
	"io"

	"github.com/docker/docker/client"
)

// Saver exports local images as a `docker load` compatible stream.
type Saver struct {
	cli *client.Client
}

func NewSaver(cli *client.Client) *Saver {
	return &Saver{cli: cli}
}

func (s *Saver) SaveImages(ctx context.Context, images []string) (io.ReadCloser, error) {
	stream, err := s.cli.ImageSave(ctx, images)
	if err != nil {
		return nil, fmt.Errorf("docker save: %w", err)
	}
	return stream, nil
}
