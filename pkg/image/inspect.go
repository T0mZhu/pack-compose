package image

import (
	"context"

	"github.com/docker/docker/client"
)

// Platform is the platform a local image was built for.
type Platform struct {
	OS           string
	Architecture string
	Variant      string
}

func (p Platform) String() string {
	if p.OS == "" && p.Architecture == "" {
		return "unknown"
	}
	if p.Variant == "" {
		return p.OS + "/" + p.Architecture
	}
	return p.OS + "/" + p.Architecture + "/" + p.Variant
}

// InspectPlatform reports the platform of an image already present in the
// local Docker daemon.
func InspectPlatform(ctx context.Context, cli *client.Client, ref string) (Platform, error) {
	info, _, err := cli.ImageInspectWithRaw(ctx, ref)
	if err != nil {
		return Platform{}, err
	}
	return Platform{OS: info.Os, Architecture: info.Architecture, Variant: info.Variant}, nil
}
