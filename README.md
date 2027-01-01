# pack-compose

一个命令行工具，用于解析 docker-compose.yaml 和 .env 文件，拉取多架构 Docker 镜像，并将其打包为 tar 文件以便离线传输。

## 功能特性

- **Compose 文件解析**：自动检测并解析 docker-compose.yaml/docker-compose.yml 文件
- **环境变量支持**：读取 .env 并完成 `${VAR}` 插值
- **多架构镜像**：支持拉取多种架构的镜像（linux/amd64、linux/arm64 等），打包时按平台分别生成归档
- **镜像打包**：镜像与项目文件写入同一个归档，可直接用 `docker load` 恢复
- **归档完整性**：包含 profile 服务镜像、compose `include`/`extends` 文件、服务级 `env_file` 与 `configs`/`secrets` 文件
- **友好的 CLI**：提供清晰的子命令（parse、pull、bundle），支持 --help
- **自定义文件路径**：使用 `-f/--file` 指定自定义的 docker-compose 文件路径
- **简化架构名称**：使用 `-i/--image-arch` 提供简化的架构名称（amd64、arm64）

## 安装

### 前置要求

- Go 1.25 或更高版本
- Docker 守护进程正在运行

### 从源码构建

```bash
git clone https://github.com/pack-compose/pack-compose.git
cd pack-compose
go mod tidy
go build -o pack-compose ./cmd/pack-compose
```

### 交叉编译

#### Linux (bash/zsh)

```bash
# Linux 64位
GOOS=linux GOARCH=amd64 go build -o pack-compose-linux-amd64 ./cmd/pack-compose

# Linux ARM64
GOOS=linux GOARCH=arm64 go build -o pack-compose-linux-arm64 ./cmd/pack-compose
```

## 使用方法

### 解析 Compose 文件

解析 docker-compose 文件，列出将被打包的镜像与文件：

```bash
pack-compose parse
```

使用自定义文件：

```bash
pack-compose parse -f ./path/to/docker-compose.yml
```

使用 `-f` 时，compose 中的相对路径、`.env` 和项目名称都以该文件所在目录为基准（与 `docker compose` 一致）。

### 拉取镜像

拉取 docker-compose 文件中引用的所有镜像：

```bash
pack-compose pull
```

拉取指定架构的镜像：

```bash
# 使用完整平台格式
pack-compose pull --platform linux/amd64,linux/arm64

# 使用简化架构名
pack-compose pull -i amd64
pack-compose pull -i arm64
pack-compose pull -i amd64,arm64
```

使用自定义文件：

```bash
pack-compose pull -f ./custom-compose.yml -i amd64
```

补充行为：

- 同时写了 `build` 和 `image` 的服务默认不拉取（镜像来自本地构建），需要时加 `--pull-buildable`；
- 私有仓库凭据自动读取 `~/.docker/config.json`（或 `$DOCKER_CONFIG`），支持 credential helper；
- `--timeout` 控制单个镜像的单次拉取超时（默认 30m，0 表示不限），失败会自动重试一次。

### 打包所有内容

解析、拉取（可选）并将镜像与项目文件打包为一个 tar：

```bash
pack-compose bundle -o ./output.tar
```

跳过拉取，使用本地镜像：

```bash
pack-compose bundle --skip-pull -o ./output.tar
```

按架构打包。`docker save` 一个归档只能导出单一平台，因此多平台需要分别打包：

```bash
# 使用完整平台格式
pack-compose bundle -p linux/amd64 -o amd64-bundle.tar
pack-compose bundle -p linux/arm64 -o arm64-bundle.tar

# 使用简化架构名
pack-compose bundle -i amd64 -o amd64-bundle.tar
pack-compose bundle -i arm64 -o arm64-bundle.tar
```

指定多个平台会直接报错并给出逐平台命令，而不是静默产出错误架构的归档。

只支持 `linux` 镜像：`-p` 的 OS 部分必须是 `linux`，`-i` 只接受架构名（如 `amd64`、`arm/v7`），其他 OS（`windows`、`darwin` 等）会立即报错。

归档内容：

- 所有镜像（`docker save` 格式），包括 `profiles` 中的服务镜像；
- compose 文件及其 `include` / `extends` 引用的文件；
- 项目根 `.env`、服务级 `env_file`、`configs` / `secrets` 引用的文件；
- 以上文件按项目目录内的相对路径存放，bind mount 指向的运行时数据不会打包（会打印提示）。

在目标机上把归档解压到**项目目录**后再 `docker load`，即可保持所有相对路径有效。

创建 gzip 压缩包：

```bash
pack-compose bundle -o ./output.tar.gz
```

压缩包需要先解压再加载：

```bash
gunzip -c output.tar.gz | docker load
```

使用自定义文件：

```bash
pack-compose bundle -f ./my-compose.yml -i amd64 -o output.tar
```

## 项目结构

```
pack-compose/
├── cmd/
│   └── pack-compose/
│       ├── main.go          # 入口文件
│       └── commands/        # CLI 命令（只做参数处理与输出）
│           ├── root.go       # 根命令、全局参数、中断取消
│           ├── project.go    # 项目解析与平台参数的公共逻辑
│           ├── parse.go      # parse 命令
│           ├── pull.go       # pull 命令
│           └── bundle.go     # bundle 命令
├── pkg/
│   ├── compose/             # compose 项目解析（镜像清单 + 随包文件）
│   ├── image/               # Docker 客户端、平台归一化、拉取与导出
│   └── bundle/              # 归档写入（流式 tar/gzip，原子落盘）
├── go.mod
├── go.sum
├── README.md
└── README.en.md
```

## 常见问题

### 磁盘空间不足

如果遇到 `no space left on device` 错误，请清理 Docker 资源：

```bash
# 清理未使用的镜像、容器、网络等
docker system prune -a

# 仅清理未使用的镜像
docker image prune -a
```

## 许可证

MIT License
