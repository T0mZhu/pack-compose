# pack-compose

A command-line tool to parse docker-compose.yaml and .env files, pull multi-architecture Docker images, and package them into tar files for offline transfer.

## Features

- **Compose File Parsing**: Automatically detects and parses docker-compose.yaml/docker-compose.yml files
- **Environment Variable Support**: Loads .env and interpolates `${VAR}` in the compose file
- **Multi-Architecture Images**: Pulls images for multiple architectures (linux/amd64, linux/arm64, etc.) and writes one archive per platform
- **Image Bundling**: Writes images and project files into a single archive loadable with `docker load`
- **Complete Archive**: Includes profile service images, `include`/`extends` files, service `env_file` and `configs`/`secrets` files
- **CLI Friendly**: Provides clear subcommands (parse, pull, bundle) with --help support
- **Custom File Path**: Use `-f/--file` to specify a custom docker-compose file path
- **Simplified Architecture**: Use `-i/--image-arch` for simple architecture names (amd64, arm64)

## Installation

### Prerequisites

- Go 1.25 or later
- Docker daemon running

### Build from Source

```bash
git clone https://github.com/pack-compose/pack-compose.git
cd pack-compose
go mod tidy
go build -o pack-compose ./cmd/pack-compose
```

### Cross-Compilation

#### Linux (bash/zsh)

```bash
# Linux 64-bit
GOOS=linux GOARCH=amd64 go build -o pack-compose-linux-amd64 ./cmd/pack-compose

# Linux ARM64
GOOS=linux GOARCH=arm64 go build -o pack-compose-linux-arm64 ./cmd/pack-compose
```

## Usage

### Parse Compose File

Parse the docker-compose file and list the images and files that would be bundled:

```bash
pack-compose parse
```

Use custom file:

```bash
pack-compose parse -f ./path/to/docker-compose.yml
```

With `-f`, relative paths inside the compose file, `.env` and the project name are
resolved against the compose file directory, matching `docker compose`.

### Pull Images

Pull all images referenced in the docker-compose file:

```bash
pack-compose pull
```

Pull images for specific architectures:

```bash
# Using full platform format
pack-compose pull --platform linux/amd64,linux/arm64

# Using simplified architecture name
pack-compose pull -i amd64
pack-compose pull -i arm64
pack-compose pull -i amd64,arm64
```

Use custom file:

```bash
pack-compose pull -f ./custom-compose.yml -i amd64
```

Behaviour notes:

- services that define both `build` and `image` are not pulled by default (the image comes from a local build); add `--pull-buildable` to include them;
- registry credentials are read from `~/.docker/config.json` (or `$DOCKER_CONFIG`), including credential helpers;
- `--timeout` limits one pull attempt per image (default 30m, `0` disables); a failed pull is retried once.

### Bundle Everything

Parse, pull (optional), and bundle the images plus the project files into one tar:

```bash
pack-compose bundle -o ./output.tar
```

Skip pulling and use local images:

```bash
pack-compose bundle --skip-pull -o ./output.tar
```

Bundle for a specific architecture. `docker save` exports a single platform per
archive, so multi-platform needs one bundle per platform:

```bash
# Using full platform format
pack-compose bundle -p linux/amd64 -o amd64-bundle.tar
pack-compose bundle -p linux/arm64 -o arm64-bundle.tar

# Using simplified architecture name
pack-compose bundle -i amd64 -o amd64-bundle.tar
pack-compose bundle -i arm64 -o arm64-bundle.tar
```

Requesting several platforms fails with the per-platform commands instead of
silently writing a bundle for the wrong architecture.

Only `linux` images are supported: the OS part of `-p` must be `linux`, and `-i`
accepts architecture names only (`amd64`, `arm/v7`, ...); any other OS
(`windows`, `darwin`, ...) is rejected immediately.

Archive contents:

- every image in `docker save` format, including images of `profiles` services;
- the compose files plus everything they `include` / `extends`;
- the project `.env`, service `env_file`s and `configs` / `secrets` files;
- these files keep their project-relative paths; bind mount data is not bundled
  (a warning lists the skipped paths).

Extract the archive into the **project directory** on the target host, then run
`docker load`, so all relative paths stay valid.

Create a gzipped bundle:

```bash
pack-compose bundle -o ./output.tar.gz
```

A compressed bundle must be decompressed before loading:

```bash
gunzip -c output.tar.gz | docker load
```

Use custom file:

```bash
pack-compose bundle -f ./my-compose.yml -i amd64 -o output.tar
```

## Project Structure

```
pack-compose/
├── cmd/
│   └── pack-compose/
│       ├── main.go          # Entry point
│       └── commands/        # CLI commands (flags and output only)
│           ├── root.go       # Root command, global flags, interrupt handling
│           ├── project.go    # Shared project resolution and platform flags
│           ├── parse.go      # Parse command
│           ├── pull.go       # Pull command
│           └── bundle.go     # Bundle command
├── pkg/
│   ├── compose/             # Compose project resolution (images + files to ship)
│   ├── image/               # Docker client, platform normalization, pull and save
│   └── bundle/              # Archive writing (streaming tar/gzip, atomic rename)
├── go.mod
├── go.sum
├── README.md
└── README.en.md
```

## FAQ

### No Space Left on Device

If you encounter `no space left on device` error, clean up Docker resources:

```bash
# Clean up unused images, containers, networks, etc.
docker system prune -a

# Only clean up unused images
docker image prune -a
```

## License

MIT License
