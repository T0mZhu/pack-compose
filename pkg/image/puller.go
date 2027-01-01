package image

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/client"
)

// Puller fetches images into the local Docker daemon.
type Puller struct {
	cli *client.Client
	// Progress receives Docker's pull progress lines. Defaults to discarding them.
	Progress io.Writer
	// Credentials resolves registry logins; nil means anonymous pulls.
	Credentials *Credentials
}

func NewPuller(cli *client.Client) *Puller {
	return &Puller{cli: cli, Progress: io.Discard}
}

// Pull fetches one image for one platform. An empty platform means the host
// platform. When Pull returns nil the image is in the daemon's local store.
func (p *Puller) Pull(ctx context.Context, ref, platform string) error {
	options := types.ImagePullOptions{Platform: platform}
	if p.Credentials != nil {
		options.RegistryAuth = encodeAuth(p.Credentials.AuthConfig(ref))
	}

	stream, err := p.cli.ImagePull(ctx, ref, options)
	if err != nil {
		return fmt.Errorf("docker pull: %w", err)
	}
	defer stream.Close()
	return p.wait(stream)
}

// wait drains the pull progress stream and fails on the first error it reports.
func (p *Puller) wait(stream io.Reader) error {
	decoder := json.NewDecoder(stream)
	var previous string
	for {
		var message pullMessage
		if err := decoder.Decode(&message); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read pull progress: %w", err)
		}
		if message.Error != "" {
			return errors.New(message.Error)
		}
		if line := message.line(); line != "" && line != previous {
			fmt.Fprintln(p.Progress, line)
			previous = line
		}
	}
}

type pullMessage struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Progress string `json:"progress"`
	Error    string `json:"error"`
}

func (m pullMessage) line() string {
	switch {
	case m.ID == "":
		return m.Status
	case m.Progress == "":
		return m.ID + ": " + m.Status
	default:
		return m.ID + ": " + m.Status + " " + m.Progress
	}
}
