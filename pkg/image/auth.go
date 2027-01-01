package image

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/distribution/reference"
	"github.com/docker/docker/api/types/registry"
)

// Credentials resolves registry credentials the way the docker CLI does:
// $DOCKER_CONFIG/config.json (default ~/.docker/config.json), including
// credential helpers, so private registries work without extra flags.
type Credentials struct {
	auths       map[string]registry.AuthConfig
	credsStore  string
	credHelpers map[string]string
}

// LoadCredentials reads the Docker CLI configuration. A missing configuration
// is not an error: pulls then run anonymously.
func LoadCredentials() (*Credentials, error) {
	path := dockerConfigPath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &Credentials{auths: map[string]registry.AuthConfig{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read docker config: %w", err)
	}
	var raw dockerConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse docker config %s: %w", path, err)
	}
	credentials := &Credentials{
		auths:       make(map[string]registry.AuthConfig, len(raw.Auths)),
		credsStore:  raw.CredsStore,
		credHelpers: raw.CredHelpers,
	}
	for server, auth := range raw.Auths {
		credentials.auths[server] = auth.toAuthConfig(server)
	}
	return credentials, nil
}

func dockerConfigPath() string {
	if dir := os.Getenv("DOCKER_CONFIG"); dir != "" {
		return filepath.Join(dir, "config.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".docker", "config.json")
}

type dockerConfig struct {
	Auths       map[string]dockerAuth `json:"auths"`
	CredsStore  string                `json:"credsStore"`
	CredHelpers map[string]string     `json:"credHelpers"`
}

type dockerAuth struct {
	Auth          string `json:"auth"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	IdentityToken string `json:"identitytoken"`
}

func (a dockerAuth) toAuthConfig(server string) registry.AuthConfig {
	config := registry.AuthConfig{
		ServerAddress: server,
		Username:      a.Username,
		Password:      a.Password,
		IdentityToken: a.IdentityToken,
	}
	if a.Auth != "" {
		if decoded, err := base64.StdEncoding.DecodeString(a.Auth); err == nil {
			if username, password, ok := strings.Cut(string(decoded), ":"); ok {
				config.Username, config.Password = username, password
			}
		}
	}
	return config
}

// AuthConfig returns the credentials to send when pulling ref. It never fails:
// unknown or unreadable credentials simply produce an anonymous pull.
func (c *Credentials) AuthConfig(ref string) registry.AuthConfig {
	if c == nil {
		return registry.AuthConfig{}
	}
	host := registryHost(ref)
	if host == "" {
		return registry.AuthConfig{}
	}

	if helper := c.helperFor(host); helper != "" {
		if config, ok := helperCredentials(helper, helperServer(host)); ok {
			return config
		}
	}

	for _, key := range registryKeys(host) {
		if config, ok := c.auths[key]; ok {
			if config.ServerAddress == "" {
				config.ServerAddress = host
			}
			return config
		}
	}
	return registry.AuthConfig{}
}

func (c *Credentials) helperFor(host string) string {
	for _, key := range registryKeys(host) {
		if helper, ok := c.credHelpers[key]; ok && helper != "" {
			return helper
		}
	}
	return c.credsStore
}

// registryHost extracts the registry domain of an image reference, e.g.
// "docker.io" for "nginx:latest" and "ghcr.io" for "ghcr.io/org/app:1".
func registryHost(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ""
	}
	return reference.Domain(named)
}

// registryKeys lists the config.json keys a registry may be stored under.
func registryKeys(host string) []string {
	if host == "docker.io" {
		return []string{"https://index.docker.io/v1/", "index.docker.io", "docker.io"}
	}
	return []string{host, "https://" + host, host + "/v1/", "https://" + host + "/v1/"}
}

func helperServer(host string) string {
	if host == "docker.io" {
		return "https://index.docker.io/v1/"
	}
	return host
}

// helperCredentials asks a docker-credential-<helper> binary for the login of
// one registry, using the standard helper protocol.
func helperCredentials(helper, server string) (registry.AuthConfig, bool) {
	command := exec.Command("docker-credential-"+helper, "get")
	command.Stdin = strings.NewReader(server)
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = io.Discard
	if err := command.Run(); err != nil {
		return registry.AuthConfig{}, false
	}

	var response struct {
		Username string `json:"Username"`
		Secret   string `json:"Secret"`
	}
	if err := json.Unmarshal(output.Bytes(), &response); err != nil {
		return registry.AuthConfig{}, false
	}
	if response.Username == "" && response.Secret == "" {
		return registry.AuthConfig{}, false
	}

	config := registry.AuthConfig{ServerAddress: server, Username: response.Username, Password: response.Secret}
	if response.Username == "<token>" {
		config.Username, config.Password, config.IdentityToken = "", "", response.Secret
	}
	return config, true
}

// encodeAuth renders credentials for the Docker API, which expects base64
// encoded JSON. Anonymous pulls get an empty header.
func encodeAuth(config registry.AuthConfig) string {
	if config.Username == "" && config.Password == "" && config.IdentityToken == "" && config.RegistryToken == "" {
		return ""
	}
	data, err := json.Marshal(config)
	if err != nil {
		return ""
	}
	return base64.URLEncoding.EncodeToString(data)
}
