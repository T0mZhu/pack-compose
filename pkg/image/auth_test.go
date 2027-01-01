package image

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/docker/api/types/registry"
)

func TestLoadCredentialsAndResolveAuth(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	writeConfig(t, dir, `{
  "auths": {
    "https://index.docker.io/v1/": {"auth": "`+base64.StdEncoding.EncodeToString([]byte("hubuser:hubpass"))+`"},
    "ghcr.io": {"auth": "`+base64.StdEncoding.EncodeToString([]byte("ghcruser:ghcrtoken"))+`"},
    "registry.example.com:5000": {"username": "example", "password": "secret"}
  },
  "credHelpers": {"quay.io": "fakehelper"},
  "credsStore": "store"
}`)

	credentials, err := LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials: %v", err)
	}

	tests := []struct {
		name         string
		ref          string
		wantUser     string
		wantPassword string
	}{
		{name: "docker hub short name", ref: "nginx:latest", wantUser: "hubuser", wantPassword: "hubpass"},
		{name: "docker hub explicit", ref: "docker.io/library/nginx:1", wantUser: "hubuser", wantPassword: "hubpass"},
		{name: "ghcr", ref: "ghcr.io/org/app:1", wantUser: "ghcruser", wantPassword: "ghcrtoken"},
		{name: "registry with port", ref: "registry.example.com:5000/app:1", wantUser: "example", wantPassword: "secret"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := credentials.AuthConfig(test.ref)
			if config.Username != test.wantUser || config.Password != test.wantPassword {
				t.Fatalf("auth = %q/%q, want %q/%q", config.Username, config.Password, test.wantUser, test.wantPassword)
			}
		})
	}

	if got := credentials.AuthConfig("unknown.example/app:1"); got.Username != "" || got.Password != "" {
		t.Errorf("unknown registry should stay anonymous, got %q/%q", got.Username, got.Password)
	}
	if got := credentials.helperFor("quay.io"); got != "fakehelper" {
		t.Errorf("helperFor(quay.io) = %q, want fakehelper", got)
	}
	if got := credentials.helperFor("ghcr.io"); got != "store" {
		t.Errorf("helperFor(ghcr.io) = %q, want the global credsStore", got)
	}
}

func TestLoadCredentialsWithoutConfigIsAnonymous(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir())

	credentials, err := LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials: %v", err)
	}
	if got := credentials.AuthConfig("nginx:latest"); got.Username != "" || got.Password != "" {
		t.Errorf("expected anonymous pull, got %q/%q", got.Username, got.Password)
	}
}

func TestEncodeAuth(t *testing.T) {
	if got := encodeAuth(registry.AuthConfig{}); got != "" {
		t.Errorf("empty credentials must not be encoded, got %q", got)
	}

	encoded := encodeAuth(registry.AuthConfig{Username: "user", Password: "pass"})
	if encoded == "" {
		t.Fatal("expected encoded credentials")
	}
	decoded, err := base64.URLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if want := `{"username":"user","password":"pass"}`; string(decoded) != want {
		t.Errorf("encoded payload = %s, want %s", decoded, want)
	}
}

func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
