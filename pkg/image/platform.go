package image

import (
	"fmt"
	"strings"
)

// supportedOS is the only image OS a bundle can carry: the archive is loaded
// on Linux hosts.
const supportedOS = "linux"

// knownArchs are the architecture names accepted as -i shorthands. An unknown
// name is rejected rather than treated as an OS, so `-i darwin/arm64` fails with
// a clear message instead of becoming `linux/darwin/arm64`.
var knownArchs = map[string]struct{}{
	"386": {}, "amd64": {}, "arm": {}, "arm64": {}, "loong64": {}, "mips": {},
	"mips64": {}, "mips64le": {}, "mipsle": {}, "ppc64": {}, "ppc64le": {},
	"riscv64": {}, "s390x": {}, "wasm": {},
}

// NormalizePlatforms merges --platform and --image-arch values into one
// ordered, de-duplicated platform list. An empty result means "host platform",
// which is what Docker selects when no platform is requested.
func NormalizePlatforms(platforms, arches []string) ([]string, error) {
	normalized := make([]string, 0, len(platforms)+len(arches))
	seen := make(map[string]struct{}, len(platforms)+len(arches))

	add := func(raw string) error {
		platform := strings.TrimSpace(raw)
		if platform == "" {
			return nil
		}
		if err := validatePlatform(platform); err != nil {
			return err
		}
		if _, ok := seen[platform]; ok {
			return nil
		}
		seen[platform] = struct{}{}
		normalized = append(normalized, platform)
		return nil
	}

	for _, platform := range platforms {
		if err := add(platform); err != nil {
			return nil, err
		}
	}

	for _, arch := range arches {
		arch = strings.TrimSpace(arch)
		if arch == "" {
			continue
		}
		// -i amd64 and -i arm/v7 are architecture shorthands under linux; a value
		// that already names the linux OS is taken as a full platform. Anything
		// else is rejected instead of being silently prefixed with linux/.
		first, _, hasSlash := strings.Cut(arch, "/")
		if hasSlash && first == supportedOS {
			if err := add(arch); err != nil {
				return nil, err
			}
			continue
		}
		if _, ok := knownArchs[first]; !ok {
			return nil, fmt.Errorf("invalid architecture %q: only %s images are supported; use -p for a full platform", arch, supportedOS)
		}
		if err := add(supportedOS + "/" + arch); err != nil {
			return nil, err
		}
	}

	return normalized, nil
}

// MatchesPlatform reports whether an image's platform satisfies a requested
// "os/arch[/variant]" value. A variant is only compared when requested.
func MatchesPlatform(requested string, actual Platform) bool {
	if actual.OS == "" && actual.Architecture == "" {
		// The daemon did not report a platform; there is nothing to verify.
		return true
	}
	parts := strings.Split(requested, "/")
	if len(parts) < 2 {
		return false
	}
	if parts[0] != actual.OS || parts[1] != actual.Architecture {
		return false
	}
	if len(parts) == 3 && parts[2] != actual.Variant {
		return false
	}
	return true
}

func validatePlatform(platform string) error {
	parts := strings.Split(platform, "/")
	if len(parts) < 2 || len(parts) > 3 {
		return fmt.Errorf("invalid platform %q: expected os/arch[/variant]; use -i for an architecture shorthand", platform)
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" || strings.ContainsAny(part, " \t") {
			return fmt.Errorf("invalid platform %q: expected os/arch[/variant]", platform)
		}
	}
	if parts[0] != supportedOS {
		return fmt.Errorf("invalid platform %q: only %s images are supported", platform, supportedOS)
	}
	return nil
}
