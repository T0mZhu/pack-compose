package image

import (
	"slices"
	"testing"
)

func TestNormalizePlatforms(t *testing.T) {
	tests := []struct {
		name      string
		platforms []string
		arches    []string
		want      []string
		wantErr   bool
	}{
		{name: "no selection means host platform"},
		{name: "arch shorthand", arches: []string{"amd64"}, want: []string{"linux/amd64"}},
		{name: "arch shorthand expands variant", arches: []string{"arm/v7"}, want: []string{"linux/arm/v7"}},
		{name: "deduplicates across flags", platforms: []string{"linux/arm64"}, arches: []string{"arm64"}, want: []string{"linux/arm64"}},
		{name: "full platform inside arch flag", arches: []string{"linux/amd64"}, want: []string{"linux/amd64"}},
		{name: "trims and drops blanks", platforms: []string{" linux/amd64 ", " "}, want: []string{"linux/amd64"}},
		{name: "keeps order", platforms: []string{"linux/arm64", "linux/amd64"}, want: []string{"linux/arm64", "linux/amd64"}},
		{name: "rejects malformed platform", platforms: []string{"linux//v8"}, wantErr: true},
		{name: "rejects bare os in platform flag", platforms: []string{"amd64"}, wantErr: true},
		{name: "rejects non-linux platform", platforms: []string{"windows/amd64"}, wantErr: true},
		{name: "rejects non-linux os in arch flag", arches: []string{"darwin/arm64"}, wantErr: true},
		{name: "rejects unknown architecture shorthand", arches: []string{"bogusarch"}, wantErr: true},
		{name: "keeps full linux platform from arch flag", arches: []string{"linux/arm/v7"}, want: []string{"linux/arm/v7"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := NormalizePlatforms(test.platforms, test.arches)
			if test.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got platforms %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestMatchesPlatform(t *testing.T) {
	tests := []struct {
		name      string
		requested string
		actual    Platform
		want      bool
	}{
		{name: "matching os and arch", requested: "linux/amd64", actual: Platform{OS: "linux", Architecture: "amd64"}, want: true},
		{name: "wrong arch", requested: "linux/arm64", actual: Platform{OS: "linux", Architecture: "amd64"}, want: false},
		{name: "wrong os", requested: "freebsd/amd64", actual: Platform{OS: "linux", Architecture: "amd64"}, want: false},
		{name: "variant ignored when not requested", requested: "linux/arm64", actual: Platform{OS: "linux", Architecture: "arm64", Variant: "v8"}, want: true},
		{name: "variant mismatch", requested: "linux/arm/v7", actual: Platform{OS: "linux", Architecture: "arm", Variant: "v6"}, want: false},
		{name: "variant match", requested: "linux/arm/v7", actual: Platform{OS: "linux", Architecture: "arm", Variant: "v7"}, want: true},
		{name: "unknown actual platform is not verified", requested: "linux/amd64", actual: Platform{}, want: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := MatchesPlatform(test.requested, test.actual); got != test.want {
				t.Fatalf("MatchesPlatform(%q, %v) = %v, want %v", test.requested, test.actual, got, test.want)
			}
		})
	}
}
